package services

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/luqmanul/principal-payment-adapter/internal/domain"
	"github.com/luqmanul/principal-payment-adapter/internal/pkg/idempotency"
	"github.com/luqmanul/principal-payment-adapter/internal/pkg/security"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories"
)

// CallbackRequest represents the incoming callback JSON payload from Principal.
type CallbackRequest struct {
	EventID   string `json:"eventId"`
	Reference string `json:"reference"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
}

// CallbackService validates and processes Principal callbacks.
type CallbackService struct {
	paymentRepo    repositories.PaymentRepository
	callbackSecret string
	logger         *slog.Logger
}

// NewCallbackService creates a new CallbackService.
func NewCallbackService(paymentRepo repositories.PaymentRepository, callbackSecret string, logger *slog.Logger) *CallbackService {
	return &CallbackService{
		paymentRepo:    paymentRepo,
		callbackSecret: callbackSecret,
		logger:         logger,
	}
}

// HandleCallback verifies the raw-body HMAC-SHA256 signature, validates the payload,
// and atomically processes the callback with event-level and payment-level deduplication.
func (s *CallbackService) HandleCallback(ctx context.Context, rawBody []byte, signature string) (*repositories.CallbackProcessResult, error) {
	if !security.VerifyHMACSHA256(s.callbackSecret, rawBody, signature) {
		return nil, domain.ErrInvalidSignature
	}

	var req CallbackRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		return nil, domain.ErrInvalidCallback
	}

	if strings.TrimSpace(req.EventID) == "" || strings.TrimSpace(req.Reference) == "" || req.Amount <= 0 {
		return nil, domain.ErrInvalidCallback
	}
	if req.Status != domain.StatusSuccess && req.Status != domain.StatusFailed {
		return nil, domain.ErrInvalidCallback
	}

	res, err := s.paymentRepo.ProcessCallback(ctx, repositories.ProcessCallbackParams{
		EventID:     req.EventID,
		Reference:   req.Reference,
		Status:      req.Status,
		Amount:      req.Amount,
		PayloadHash: idempotency.HashRawBytes(rawBody),
		RawPayload:  rawBody,
	})
	if err != nil {
		return nil, err
	}

	s.logger.InfoContext(ctx, "processed principal callback",
		"event_id", req.EventID,
		"reference", req.Reference,
		"incoming_status", req.Status,
		"final_status", res.Payment.Status,
		"duplicate", res.Duplicate,
		"applied", res.Applied,
		"conflict", res.Conflict,
	)

	return res, nil
}
