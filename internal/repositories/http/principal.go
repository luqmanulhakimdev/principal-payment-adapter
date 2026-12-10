package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/luqmanul/principal-payment-adapter/internal/domain"
)

// PaymentRequest is the payload sent to Mock Principal's POST /principal/payments endpoint.
type PaymentRequest struct {
	Reference string `json:"reference"`
	BillID    string `json:"billId"`
	Amount    int64  `json:"amount"`
}

// PaymentResponse is the response returned by Mock Principal.
type PaymentResponse struct {
	Reference string `json:"reference"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
}

// Client communicates with the Mock Principal HTTP service.
type Client interface {
	SubmitPayment(ctx context.Context, reference, billID string, amount int64) (*PaymentResponse, []byte, error)
}

// HTTPClient implements Client over HTTP/JSON.
type HTTPClient struct {
	baseURL    string
	httpClient *stdhttp.Client
}

// NewHTTPClient creates an HTTPClient with the given base URL and timeout.
func NewHTTPClient(baseURL string, timeout time.Duration) *HTTPClient {
	return &HTTPClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &stdhttp.Client{
			Timeout: timeout,
		},
	}
}

// SubmitPayment sends a payment request to Mock Principal and returns the parsed response and raw body.
func (c *HTTPClient) SubmitPayment(ctx context.Context, reference, billID string, amount int64) (*PaymentResponse, []byte, error) {
	reqBody, err := json.Marshal(PaymentRequest{
		Reference: reference,
		BillID:    billID,
		Amount:    amount,
	})
	if err != nil {
		return nil, nil, err
	}

	req, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodPost, c.baseURL+"/principal/payments", bytes.NewReader(reqBody))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if isTimeoutError(err) {
			return nil, nil, &domain.AppError{
				Code:       domain.ErrPrincipalTimeout.Code,
				Message:    domain.ErrPrincipalTimeout.Message,
				HTTPStatus: domain.ErrPrincipalTimeout.HTTPStatus,
				Err:        err,
			}
		}
		return nil, nil, &domain.AppError{
			Code:       domain.ErrPrincipalError.Code,
			Message:    domain.ErrPrincipalError.Message,
			HTTPStatus: domain.ErrPrincipalError.HTTPStatus,
			Err:        err,
		}
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, &domain.AppError{
			Code:       domain.ErrPrincipalError.Code,
			Message:    "Failed to read principal response",
			HTTPStatus: domain.ErrPrincipalError.HTTPStatus,
			Err:        err,
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, rawBody, &domain.AppError{
			Code:       domain.ErrPrincipalError.Code,
			Message:    fmt.Sprintf("Principal returned HTTP %d", resp.StatusCode),
			HTTPStatus: domain.ErrPrincipalError.HTTPStatus,
		}
	}

	var parsed PaymentResponse
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return nil, rawBody, &domain.AppError{
			Code:       domain.ErrPrincipalError.Code,
			Message:    "Invalid JSON response from principal",
			HTTPStatus: domain.ErrPrincipalError.HTTPStatus,
			Err:        err,
		}
	}

	return &parsed, rawBody, nil
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
