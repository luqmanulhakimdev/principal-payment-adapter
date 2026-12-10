package handler

import (
	"encoding/json"
	"net/http"

	"github.com/luqmanul/principal-payment-adapter/internal/domain"
)

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorResponse struct {
	Error         errorBody `json:"error"`
	TransactionID string    `json:"transactionId,omitempty"`
	Status        string    `json:"status,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error, payment *domain.Payment) {
	appErr := domain.AsAppError(err)
	resp := errorResponse{
		Error: errorBody{
			Code:    appErr.Code,
			Message: appErr.Message,
		},
	}
	if payment != nil {
		resp.TransactionID = payment.Reference
		resp.Status = payment.Status
	}
	writeJSON(w, appErr.HTTPStatus, resp)
}
