package handler

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/luqmanul/principal-payment-adapter/internal/domain"
	"github.com/luqmanul/principal-payment-adapter/internal/services"
)

// CallbackHandler handles incoming Principal callback webhooks.
type CallbackHandler struct {
	callbackService *services.CallbackService
	logger          *slog.Logger
}

// NewCallbackHandler creates a new CallbackHandler.
func NewCallbackHandler(callbackService *services.CallbackService, logger *slog.Logger) *CallbackHandler {
	return &CallbackHandler{
		callbackService: callbackService,
		logger:          logger,
	}
}

// HandlePrincipalCallback handles POST /callbacks/principal.
func (h *CallbackHandler) HandlePrincipalCallback(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, domain.ErrInvalidCallback, nil)
		return
	}

	signature := r.Header.Get("X-Signature")
	res, err := h.callbackService.HandleCallback(r.Context(), rawBody, signature)
	if err != nil {
		appErr := domain.AsAppError(err)
		if appErr.HTTPStatus >= 500 {
			h.logger.ErrorContext(r.Context(), "callback processing failed", "error", err.Error())
		}
		writeError(w, err, nil)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":        "OK",
		"transactionId": res.Payment.Reference,
		"paymentStatus": res.Payment.Status,
		"duplicate":     res.Duplicate,
	})
}
