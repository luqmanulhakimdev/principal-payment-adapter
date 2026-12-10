package handler

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/luqmanul/principal-payment-adapter/internal/domain"
	"github.com/luqmanul/principal-payment-adapter/internal/middleware"
	"github.com/luqmanul/principal-payment-adapter/internal/services"
)

// PaymentHandler handles payment creation and retry HTTP endpoints.
type PaymentHandler struct {
	paymentService *services.PaymentService
	logger         *slog.Logger
}

// NewPaymentHandler creates a new PaymentHandler.
func NewPaymentHandler(paymentService *services.PaymentService, logger *slog.Logger) *PaymentHandler {
	return &PaymentHandler{
		paymentService: paymentService,
		logger:         logger,
	}
}

type createPaymentRequest struct {
	BillID string `json:"billId"`
	Amount int64  `json:"amount"`
}

type paymentResponse struct {
	TransactionID string `json:"transactionId"`
	Status        string `json:"status"`
}

// CreatePayment handles POST /payments.
func (h *PaymentHandler) CreatePayment(w http.ResponseWriter, r *http.Request) {
	outlet, ok := middleware.OutletFromContext(r.Context())
	if !ok {
		writeError(w, domain.ErrUnauthorized, nil)
		return
	}

	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		writeError(w, domain.ErrMissingIdempotencyKey, nil)
		return
	}

	var req createPaymentRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, domain.ErrInvalidRequest, nil)
		return
	}

	payment, err := h.paymentService.CreatePayment(r.Context(), outlet, idempotencyKey, req.BillID, req.Amount)
	if err != nil {
		appErr := domain.AsAppError(err)
		if appErr.HTTPStatus >= 500 {
			h.logger.ErrorContext(r.Context(), "create payment failed", "error", err.Error())
		}
		writeError(w, err, payment)
		return
	}

	writeJSON(w, http.StatusAccepted, paymentResponse{
		TransactionID: payment.Reference,
		Status:        payment.Status,
	})
}

// RetryPayment handles POST /internal/payments/{transactionId}/retry.
func (h *PaymentHandler) RetryPayment(w http.ResponseWriter, r *http.Request) {
	transactionID := chi.URLParam(r, "transactionId")
	if transactionID == "" {
		writeError(w, domain.ErrInvalidRequest, nil)
		return
	}

	payment, err := h.paymentService.RetryPayment(r.Context(), transactionID)
	if err != nil {
		appErr := domain.AsAppError(err)
		if appErr.HTTPStatus >= 500 {
			h.logger.ErrorContext(r.Context(), "retry payment failed", "transaction_id", transactionID, "error", err.Error())
		}
		writeError(w, err, payment)
		return
	}

	writeJSON(w, http.StatusOK, paymentResponse{
		TransactionID: payment.Reference,
		Status:        payment.Status,
	})
}
