package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	mockrepo "github.com/luqmanul/principal-payment-adapter/mock/repository"
	mocksvc "github.com/luqmanul/principal-payment-adapter/mock/service"
)

// MockHandler exposes Mock Principal payment and development-only admin endpoints.
type MockHandler struct {
	svc    *mocksvc.MockService
	logger *slog.Logger
}

// NewMockHandler creates a new MockHandler.
func NewMockHandler(svc *mocksvc.MockService, logger *slog.Logger) *MockHandler {
	return &MockHandler{svc: svc, logger: logger}
}

// NewRouter builds the Chi router for Mock Principal.
func NewRouter(h *MockHandler) http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(chimw.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Post("/principal/payments", h.ProcessPayment)

	// Development/testing-only admin endpoints (must not be exposed in production).
	r.Route("/mock/admin", func(r chi.Router) {
		r.Post("/scenario", h.SetScenario)
		r.Post("/payments/{reference}/resolve", h.ResolvePayment)
		r.Post("/callbacks/send", h.SendCallback)
		r.Get("/payments", h.ListPayments)
	})

	return r
}

type processPaymentReq struct {
	Reference string `json:"reference"`
	BillID    string `json:"billId"`
	Amount    int64  `json:"amount"`
}

func (h *MockHandler) ProcessPayment(w http.ResponseWriter, r *http.Request) {
	var req processPaymentReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if req.Reference == "" || req.BillID == "" || req.Amount <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "reference, billId, and positive amount are required"})
		return
	}

	payment, err := h.svc.ProcessPayment(r.Context(), req.Reference, req.BillID, req.Amount)
	if err != nil {
		if errors.Is(err, mockrepo.ErrMockPayloadMismatch) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		h.logger.ErrorContext(r.Context(), "mock principal process payment error", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"reference": payment.Reference,
		"status":    payment.Status,
		"amount":    payment.Amount,
	})
}

type setScenarioReq struct {
	Mode               string `json:"mode"`
	DelayMs            int64  `json:"delayMs"`
	AfterTimeoutStatus string `json:"afterTimeoutStatus"`
	CallbackURL        string `json:"callbackUrl"`
}

func (h *MockHandler) SetScenario(w http.ResponseWriter, r *http.Request) {
	var req setScenarioReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}

	cfg := mocksvc.ScenarioConfig{
		Mode:              req.Mode,
		Delay:             time.Duration(req.DelayMs) * time.Millisecond,
		AfterTimeoutState: req.AfterTimeoutStatus,
		CallbackURL:       req.CallbackURL,
	}
	h.svc.SetScenario(cfg)
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "scenario": h.svc.GetScenario()})
}

type resolveReq struct {
	Status string `json:"status"`
}

func (h *MockHandler) ResolvePayment(w http.ResponseWriter, r *http.Request) {
	reference := chi.URLParam(r, "reference")
	var req resolveReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if req.Status != "PENDING" && req.Status != "SUCCESS" && req.Status != "FAILED" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "status must be PENDING, SUCCESS, or FAILED"})
		return
	}

	p, err := h.svc.ResolvePayment(r.Context(), reference, req.Status)
	if err != nil {
		if errors.Is(err, mockrepo.ErrMockNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type sendCallbackReq struct {
	TargetURL string `json:"targetUrl"`
	EventID   string `json:"eventId"`
	Reference string `json:"reference"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
	Count     int    `json:"count"`
}

func (h *MockHandler) SendCallback(w http.ResponseWriter, r *http.Request) {
	var req sendCallbackReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}

	statusCode, respBody, err := h.svc.SendCallback(r.Context(), req.TargetURL, req.EventID, req.Reference, req.Status, req.Amount, req.Count)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"adapterStatusCode": statusCode,
		"adapterResponse":   string(respBody),
	})
}

func (h *MockHandler) ListPayments(w http.ResponseWriter, r *http.Request) {
	payments, err := h.svc.ListPayments(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"payments": payments})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
