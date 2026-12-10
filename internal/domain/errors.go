package domain

import (
	"errors"
	"net/http"
)

// AppError represents a structured domain error mapped to an HTTP status code.
type AppError struct {
	Code       string
	Message    string
	HTTPStatus int
	Err        error
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *AppError) Unwrap() error {
	return e.Err
}

// Sentinel domain errors.
var (
	ErrUnauthorized = &AppError{
		Code:       "UNAUTHORIZED",
		Message:    "Invalid or missing authentication token",
		HTTPStatus: http.StatusUnauthorized,
	}
	ErrMissingIdempotencyKey = &AppError{
		Code:       "MISSING_IDEMPOTENCY_KEY",
		Message:    "Idempotency-Key header is required",
		HTTPStatus: http.StatusBadRequest,
	}
	ErrInvalidRequest = &AppError{
		Code:       "INVALID_REQUEST",
		Message:    "Invalid request payload",
		HTTPStatus: http.StatusBadRequest,
	}
	ErrInvalidAmount = &AppError{
		Code:       "INVALID_AMOUNT",
		Message:    "Amount must be a positive integer matching the bill amount",
		HTTPStatus: http.StatusBadRequest,
	}
	ErrBillNotFound = &AppError{
		Code:       "BILL_NOT_FOUND",
		Message:    "Bill not found",
		HTTPStatus: http.StatusNotFound,
	}
	ErrBillForbidden = &AppError{
		Code:       "BILL_FORBIDDEN",
		Message:    "Bill does not belong to the authenticated outlet",
		HTTPStatus: http.StatusForbidden,
	}
	ErrIdempotencyConflict = &AppError{
		Code:       "IDEMPOTENCY_CONFLICT",
		Message:    "Idempotency key already exists with a different payload",
		HTTPStatus: http.StatusConflict,
	}
	ErrBillAlreadyReserved = &AppError{
		Code:       "BILL_ALREADY_RESERVED",
		Message:    "Bill already has an accepted payment transaction",
		HTTPStatus: http.StatusConflict,
	}
	ErrPaymentNotFound = &AppError{
		Code:       "PAYMENT_NOT_FOUND",
		Message:    "Payment transaction not found",
		HTTPStatus: http.StatusNotFound,
	}
	ErrInvalidSignature = &AppError{
		Code:       "INVALID_SIGNATURE",
		Message:    "Invalid callback signature",
		HTTPStatus: http.StatusUnauthorized,
	}
	ErrInvalidCallback = &AppError{
		Code:       "INVALID_CALLBACK",
		Message:    "Invalid callback payload",
		HTTPStatus: http.StatusUnprocessableEntity,
	}
	ErrCallbackAmountMismatch = &AppError{
		Code:       "AMOUNT_MISMATCH",
		Message:    "Callback amount does not match payment amount",
		HTTPStatus: http.StatusUnprocessableEntity,
	}
	ErrPrincipalTimeout = &AppError{
		Code:       "PRINCIPAL_TIMEOUT",
		Message:    "Principal service timed out",
		HTTPStatus: http.StatusGatewayTimeout,
	}
	ErrPrincipalError = &AppError{
		Code:       "PRINCIPAL_ERROR",
		Message:    "Principal service returned an error",
		HTTPStatus: http.StatusBadGateway,
	}
)

// AsAppError extracts an AppError if present, or returns a generic internal error.
func AsAppError(err error) *AppError {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return &AppError{
		Code:       "INTERNAL_ERROR",
		Message:    "An internal error occurred",
		HTTPStatus: http.StatusInternalServerError,
		Err:        err,
	}
}
