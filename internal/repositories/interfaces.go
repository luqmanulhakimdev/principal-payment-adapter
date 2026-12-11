package repositories

import (
	"context"

	"github.com/google/uuid"
	"github.com/luqmanul/principal-payment-adapter/internal/domain"
)

// OutletRepository defines persistence operations for outlets.
type OutletRepository interface {
	GetByToken(ctx context.Context, token string) (*domain.Outlet, error)
}

// BillRepository defines persistence operations for bills.
type BillRepository interface {
	GetByBillID(ctx context.Context, billID string) (*domain.Bill, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Bill, error)
}

// CreatePaymentParams holds the input needed to atomically create or retrieve an idempotent payment.
type CreatePaymentParams struct {
	Reference          string
	OutletID           uuid.UUID
	BillID             uuid.UUID
	IdempotencyKey     string
	RequestPayloadHash string
	Amount             int64
}

// StatusTransitionParams holds the input for applying a payment status transition.
type StatusTransitionParams struct {
	PaymentID         uuid.UUID
	TargetStatus      string
	Source            string
	Reason            string
	PrincipalResponse []byte
	RawPayload        []byte
}

// TransitionResult describes the outcome of a status transition attempt.
type TransitionResult struct {
	Payment    *domain.Payment
	Applied    bool
	Idempotent bool
	Conflict   bool
}

// ProcessCallbackParams holds the input for atomic callback processing.
type ProcessCallbackParams struct {
	EventID     string
	Reference   string
	Status      string
	Amount      int64
	PayloadHash string
	RawPayload  []byte
}

// CallbackProcessResult describes the outcome of processing a callback.
type CallbackProcessResult struct {
	Payment   *domain.Payment
	Duplicate bool
	Applied   bool
	Conflict  bool
}

// PaymentRepository defines persistence operations for payments, history, callbacks, and conflicts.
type PaymentRepository interface {
	CreateOrGetIdempotent(ctx context.Context, params CreatePaymentParams) (*domain.Payment, bool, error)
	GetByReference(ctx context.Context, reference string) (*domain.Payment, error)
	ApplyStatusTransition(ctx context.Context, params StatusTransitionParams) (*TransitionResult, error)
	ProcessCallback(ctx context.Context, params ProcessCallbackParams) (*CallbackProcessResult, error)
}

// PrincipalPaymentRequest is the payload sent to Mock Principal's POST /principal/payments endpoint.
type PrincipalPaymentRequest struct {
	Reference string `json:"reference"`
	BillID    string `json:"billId"`
	Amount    int64  `json:"amount"`
}

// PrincipalPaymentResponse is the response returned by Mock Principal.
type PrincipalPaymentResponse struct {
	Reference string `json:"reference"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
}

// PrincipalClient communicates with the Mock Principal HTTP service.
type PrincipalClient interface {
	SubmitPayment(ctx context.Context, reference, billID string, amount int64) (*PrincipalPaymentResponse, []byte, error)
}
