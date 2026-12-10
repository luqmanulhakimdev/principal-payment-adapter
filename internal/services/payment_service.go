package services

import (
	"context"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/luqmanul/principal-payment-adapter/internal/domain"
	"github.com/luqmanul/principal-payment-adapter/internal/pkg/idempotency"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories"
	httprepo "github.com/luqmanul/principal-payment-adapter/internal/repositories/http"
)

// PaymentService orchestrates payment creation, idempotency, principal submission, and retries.
type PaymentService struct {
	billRepo        repositories.BillRepository
	paymentRepo     repositories.PaymentRepository
	principalClient httprepo.Client
	logger          *slog.Logger
}

// NewPaymentService creates a new PaymentService.
func NewPaymentService(
	billRepo repositories.BillRepository,
	paymentRepo repositories.PaymentRepository,
	principalClient httprepo.Client,
	logger *slog.Logger,
) *PaymentService {
	return &PaymentService{
		billRepo:        billRepo,
		paymentRepo:     paymentRepo,
		principalClient: principalClient,
		logger:          logger,
	}
}

// CreatePayment validates the request, enforces idempotency and bill uniqueness via PostgreSQL,
// and submits the payment to the Principal only for the winning request.
func (s *PaymentService) CreatePayment(ctx context.Context, outlet *domain.Outlet, idempotencyKey, billID string, amount int64) (*domain.Payment, error) {
	if strings.TrimSpace(idempotencyKey) == "" {
		return nil, domain.ErrMissingIdempotencyKey
	}
	if strings.TrimSpace(billID) == "" {
		return nil, domain.ErrInvalidRequest
	}
	if amount <= 0 {
		return nil, domain.ErrInvalidAmount
	}

	bill, err := s.billRepo.GetByBillID(ctx, billID)
	if err != nil {
		return nil, err
	}
	if bill.OutletID != outlet.ID {
		return nil, domain.ErrBillForbidden
	}
	if bill.Amount != amount {
		return nil, domain.ErrInvalidAmount
	}
	if bill.Status == domain.BillStatusPaid {
		return nil, domain.ErrBillAlreadyReserved
	}

	payloadHash := idempotency.HashPaymentPayload(billID, amount)
	candidateRef := "TRX-" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:12])

	payment, created, err := s.paymentRepo.CreateOrGetIdempotent(ctx, repositories.CreatePaymentParams{
		Reference:          candidateRef,
		OutletID:           outlet.ID,
		BillID:             bill.ID,
		IdempotencyKey:     idempotencyKey,
		RequestPayloadHash: payloadHash,
		Amount:             amount,
	})
	if err != nil {
		return nil, err
	}

	// Duplicate idempotent request: return existing payment without calling Principal again.
	if !created {
		s.logger.InfoContext(ctx, "returning existing idempotent payment",
			"reference", payment.Reference,
			"status", payment.Status,
			"outlet_code", outlet.Code,
		)
		return payment, nil
	}

	// Winning request: submit to Principal over HTTP.
	resp, rawResp, err := s.principalClient.SubmitPayment(ctx, payment.Reference, bill.BillID, payment.Amount)
	if err != nil {
		// Keep payment PENDING in DB so it can be retried with the same reference.
		s.logger.WarnContext(ctx, "principal submission failed; keeping payment PENDING",
			"reference", payment.Reference,
			"error", err.Error(),
		)
		return payment, err
	}

	tRes, err := s.paymentRepo.ApplyStatusTransition(ctx, repositories.StatusTransitionParams{
		PaymentID:         payment.ID,
		TargetStatus:      resp.Status,
		Source:            domain.SourcePrincipalResponse,
		Reason:            "Initial principal HTTP response",
		PrincipalResponse: rawResp,
		RawPayload:        rawResp,
	})
	if err != nil {
		return nil, err
	}

	return tRes.Payment, nil
}

// RetryPayment re-submits a PENDING payment to Principal using its original reference, billId, and amount.
func (s *PaymentService) RetryPayment(ctx context.Context, reference string) (*domain.Payment, error) {
	payment, err := s.paymentRepo.GetByReference(ctx, reference)
	if err != nil {
		return nil, err
	}

	// Terminal statuses must never be overwritten or retried.
	if domain.IsFinalStatus(payment.Status) {
		return payment, nil
	}

	bill, err := s.billRepo.GetByID(ctx, payment.BillID)
	if err != nil {
		return nil, err
	}

	resp, rawResp, err := s.principalClient.SubmitPayment(ctx, payment.Reference, bill.BillID, payment.Amount)
	if err != nil {
		s.logger.WarnContext(ctx, "principal retry failed; preserving PENDING status",
			"reference", payment.Reference,
			"error", err.Error(),
		)
		return payment, err
	}

	tRes, err := s.paymentRepo.ApplyStatusTransition(ctx, repositories.StatusTransitionParams{
		PaymentID:         payment.ID,
		TargetStatus:      resp.Status,
		Source:            domain.SourceRetry,
		Reason:            "Retry principal HTTP response",
		PrincipalResponse: rawResp,
		RawPayload:        rawResp,
	})
	if err != nil {
		return nil, err
	}

	return tRes.Payment, nil
}
