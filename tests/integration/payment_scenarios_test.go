package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/luqmanul/principal-payment-adapter/internal/pkg/security"
	mocksvc "github.com/luqmanul/principal-payment-adapter/mock/service"
	"github.com/luqmanul/principal-payment-adapter/tests/fixtures"
)

type paymentResp struct {
	TransactionID string `json:"transactionId"`
	Status        string `json:"status"`
}

func postPayment(t *testing.T, baseURL, token, idempotencyKey, billID string, amount int64) (int, []byte) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"billId": billID,
		"amount": amount,
	})
	req, err := http.NewRequest(http.MethodPost, baseURL+"/payments", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func postCallbackRaw(t *testing.T, baseURL, signature string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+"/callbacks/principal", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new callback request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", signature)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do callback request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// TEST 3 — Timeout after Principal processing
func Test3_TimeoutAfterPrincipalProcessing(t *testing.T) {
	// Adapter HTTP timeout = 150ms; Mock Principal records payment and delays 350ms.
	env := fixtures.Setup(t, 150*time.Millisecond)

	env.MockService.SetScenario(mocksvc.ScenarioConfig{
		Mode:              mocksvc.ScenarioTimeoutAfterRecord,
		Delay:             350 * time.Millisecond,
		AfterTimeoutState: "SUCCESS",
	})

	code, raw := postPayment(t, env.AdapterServer.URL, env.Token, "timeout-key-1", env.Bill1ID, 60000)
	if code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504 on principal timeout, got %d: %s", code, string(raw))
	}

	var errResp paymentResp
	_ = json.Unmarshal(raw, &errResp)
	if errResp.TransactionID == "" {
		t.Fatalf("expected transactionId in timeout response, got: %s", string(raw))
	}

	// Adapter transaction remains PENDING in PostgreSQL.
	if got := env.GetPaymentStatus(t, errResp.TransactionID); got != "PENDING" {
		t.Fatalf("expected PENDING after timeout, got %s", got)
	}

	// Wait for the Mock Principal goroutine from the first request to finish its sleep if still running.
	time.Sleep(250 * time.Millisecond)

	// Retry using the same reference via internal retry endpoint.
	retryReq, err := http.NewRequest(http.MethodPost, env.AdapterServer.URL+"/internal/payments/"+errResp.TransactionID+"/retry", nil)
	if err != nil {
		t.Fatalf("new retry request: %v", err)
	}
	retryResp, err := http.DefaultClient.Do(retryReq)
	if err != nil {
		t.Fatalf("do retry request: %v", err)
	}
	defer retryResp.Body.Close()
	retryRaw, _ := io.ReadAll(retryResp.Body)
	if retryResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on retry, got %d: %s", retryResp.StatusCode, string(retryRaw))
	}

	var pr paymentResp
	_ = json.Unmarshal(retryRaw, &pr)
	if pr.TransactionID != errResp.TransactionID {
		t.Fatalf("expected retry to reuse reference %s, got %s", errResp.TransactionID, pr.TransactionID)
	}
	if pr.Status != "SUCCESS" {
		t.Fatalf("expected retry status SUCCESS, got %s", pr.Status)
	}

	if got := env.GetPaymentStatus(t, errResp.TransactionID); got != "SUCCESS" {
		t.Fatalf("expected DB status SUCCESS, got %s", got)
	}
	if got := env.CountMockProcesses(t); got != 1 {
		t.Fatalf("expected mock principal processing count 1, got %d", got)
	}
}

// TEST 6 — Invalid and conflicting callbacks
func Test6_InvalidAndConflictingCallbacks(t *testing.T) {
	env := fixtures.Setup(t, 2*time.Second)

	code, raw := postPayment(t, env.AdapterServer.URL, env.Token, "cb-invalid-1", env.Bill1ID, 60000)
	if code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", code, string(raw))
	}
	var pr paymentResp
	_ = json.Unmarshal(raw, &pr)

	// A. Invalid signature
	bodyA, _ := json.Marshal(map[string]any{
		"eventId":   "EVT-BAD-SIG",
		"reference": pr.TransactionID,
		"status":    "SUCCESS",
		"amount":    60000,
	})
	codeA, _ := postCallbackRaw(t, env.AdapterServer.URL, "deadbeef", bodyA)
	if codeA != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid signature, got %d", codeA)
	}
	if got := env.GetPaymentStatus(t, pr.TransactionID); got != "PENDING" {
		t.Fatalf("expected status PENDING after invalid signature, got %s", got)
	}

	// B. Unknown reference
	bodyB, _ := json.Marshal(map[string]any{
		"eventId":   "EVT-UNKNOWN-REF",
		"reference": "TRX-DOES-NOT-EXIST",
		"status":    "SUCCESS",
		"amount":    60000,
	})
	sigB := security.SignHMACSHA256(env.CallbackSecret, bodyB)
	codeB, _ := postCallbackRaw(t, env.AdapterServer.URL, sigB, bodyB)
	if codeB != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown reference, got %d", codeB)
	}

	// C. Amount mismatch
	bodyC, _ := json.Marshal(map[string]any{
		"eventId":   "EVT-BAD-AMT",
		"reference": pr.TransactionID,
		"status":    "SUCCESS",
		"amount":    99999,
	})
	sigC := security.SignHMACSHA256(env.CallbackSecret, bodyC)
	codeC, _ := postCallbackRaw(t, env.AdapterServer.URL, sigC, bodyC)
	if codeC != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for amount mismatch, got %d", codeC)
	}
	if got := env.GetPaymentStatus(t, pr.TransactionID); got != "PENDING" {
		t.Fatalf("expected status PENDING after amount mismatch, got %s", got)
	}
	if got := env.CountFinalTransitions(t, pr.TransactionID); got != 0 {
		t.Fatalf("expected 0 final transitions after invalid callbacks, got %d", got)
	}

	// Finalize payment as SUCCESS
	bodyOK, _ := json.Marshal(map[string]any{
		"eventId":   "EVT-OK-1",
		"reference": pr.TransactionID,
		"status":    "SUCCESS",
		"amount":    60000,
	})
	sigOK := security.SignHMACSHA256(env.CallbackSecret, bodyOK)
	codeOK, _ := postCallbackRaw(t, env.AdapterServer.URL, sigOK, bodyOK)
	if codeOK != http.StatusOK {
		t.Fatalf("expected 200 for valid SUCCESS callback, got %d", codeOK)
	}

	// Send valid conflicting FAILED callback
	bodyConflict, _ := json.Marshal(map[string]any{
		"eventId":   "EVT-CONFLICT-1",
		"reference": pr.TransactionID,
		"status":    "FAILED",
		"amount":    60000,
	})
	sigConflict := security.SignHMACSHA256(env.CallbackSecret, bodyConflict)
	codeConflict, _ := postCallbackRaw(t, env.AdapterServer.URL, sigConflict, bodyConflict)
	if codeConflict != http.StatusOK {
		t.Fatalf("expected 200 for conflicting callback (recorded for review), got %d", codeConflict)
	}

	if got := env.GetPaymentStatus(t, pr.TransactionID); got != "SUCCESS" {
		t.Fatalf("expected existing status SUCCESS to be preserved, got %s", got)
	}
	if got := env.CountConflicts(t, pr.TransactionID); got != 1 {
		t.Fatalf("expected 1 conflict record, got %d", got)
	}
	if got := env.CountFinalTransitions(t, pr.TransactionID); got != 1 {
		t.Fatalf("expected 1 final transition, got %d", got)
	}
}

// TEST 7 — Invalid amount and token
func Test7_InvalidAmountAndToken(t *testing.T) {
	env := fixtures.Setup(t, 2*time.Second)

	cases := []struct {
		name           string
		token          string
		amount         int64
		expectedStatus int
	}{
		{"amount zero", env.Token, 0, http.StatusBadRequest},
		{"negative amount", env.Token, -1000, http.StatusBadRequest},
		{"amount mismatch", env.Token, 50000, http.StatusBadRequest},
		{"invalid token", "wrong-token", 60000, http.StatusUnauthorized},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := "invalid-case-" + string(rune('a'+i))
			code, _ := postPayment(t, env.AdapterServer.URL, tc.token, key, env.Bill1ID, tc.amount)
			if code != tc.expectedStatus {
				t.Fatalf("%s: expected %d, got %d", tc.name, tc.expectedStatus, code)
			}
		})
	}

	if got := env.CountPayments(t); got != 0 {
		t.Fatalf("expected 0 payments created, got %d", got)
	}
	if got := env.CountMockProcesses(t); got != 0 {
		t.Fatalf("expected 0 mock principal processes, got %d", got)
	}

	// Also verify context.Background() query works cleanly.
	var billStatus string
	if err := env.Pool.QueryRow(context.Background(), `SELECT status FROM bills WHERE id = $1`, env.Bill1PK).Scan(&billStatus); err != nil {
		t.Fatalf("query bill status: %v", err)
	}
	if billStatus != "UNPAID" {
		t.Fatalf("expected bill to remain UNPAID, got %s", billStatus)
	}
}
