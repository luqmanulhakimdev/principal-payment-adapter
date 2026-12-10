package handler

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/luqmanul/principal-payment-adapter/internal/middleware"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories"
)

// NewRouter builds the Chi router for the Payment Adapter service.
func NewRouter(
	outletRepo repositories.OutletRepository,
	paymentHandler *PaymentHandler,
	callbackHandler *CallbackHandler,
	logger *slog.Logger,
) http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(chimw.Recoverer)
	r.Use(middleware.RequestLogger(logger))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Group(func(r chi.Router) {
		r.Use(middleware.BearerAuth(outletRepo))
		r.Post("/payments", paymentHandler.CreatePayment)
	})

	r.Post("/internal/payments/{transactionId}/retry", paymentHandler.RetryPayment)
	r.Post("/callbacks/principal", callbackHandler.HandlePrincipalCallback)

	return r
}
