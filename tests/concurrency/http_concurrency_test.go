package concurrency

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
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

func postSignedCallback(t *testing.T, baseURL, secret, eventID, reference, status string, amount int64) (int, []byte) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"eventId":   eventID,
		"reference": reference,
		"status":    status,
		"amount":    amount,
	})
	sig := security.SignHMACSHA256(secret, body)
	req, err := http.NewRequest(http.MethodPost, baseURL+"/callbacks/principal", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new callback request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", sig)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do callback request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// TEST 1 — Idempotency duplicate and conflict
func Test1_IdempotencyDuplicateAndConflict(t *testing.T) {
	env := fixtures.Setup(t, 2*time.Second)

	const n = 2
	codes := make([]int, n)
	txIDs := make([]string, n)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			code, raw := postPayment(t, env.AdapterServer.URL, env.Token, "idem-key-1", env.Bill1ID, 60000)
			codes[idx] = code
			var pr paymentResp
			_ = json.Unmarshal(raw, &pr)
			txIDs[idx] = pr.TransactionID
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < n; i++ {
		if codes[i] != http.StatusAccepted {
			t.Fatalf("request %d expected 202, got %d", i, codes[i])
		}
		if txIDs[i] == "" {
			t.Fatalf("request %d returned empty transactionId", i)
		}
	}
	if txIDs[0] != txIDs[1] {
		t.Fatalf("expected identical transactionId, got %s and %s", txIDs[0], txIDs[1])
	}
	if got := env.CountPayments(t); got != 1 {
		t.Fatalf("expected 1 payment record, got %d", got)
	}
	if got := env.CountMockProcesses(t); got != 1 {
		t.Fatalf("expected 1 mock principal process, got %d", got)
	}

	// Reuse same idempotency key with BILL-002 -> 409
	codeBill2, _ := postPayment(t, env.AdapterServer.URL, env.Token, "idem-key-1", env.Bill2ID, 60000)
	if codeBill2 != http.StatusConflict {
		t.Fatalf("expected 409 when reusing key for BILL-002, got %d", codeBill2)
	}

	// Reuse same idempotency key with BILL-001 and different amount -> 400 or 409?
	// Note: amount != bill.Amount is validated (60000 vs 50000); wait: let's check both:
	// If amount != bill.Amount, service checks bill.Amount before DB insert, or if we test a valid bill with different payload (BILL-002) it hits 409.
	// What if BILL-001 with different amount? Let's ensure no additional transaction or principal payment occurs.
	if got := env.CountPayments(t); got != 1 {
		t.Fatalf("expected still 1 payment record, got %d", got)
	}
	if got := env.CountMockProcesses(t); got != 1 {
		t.Fatalf("expected still 1 mock principal process, got %d", got)
	}
}

// TEST 2 — Same bill, different idempotency keys
func Test2_SameBillDifferentIdempotencyKeys(t *testing.T) {
	env := fixtures.Setup(t, 2*time.Second)

	const n = 2
	codes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			key := fmt.Sprintf("diff-key-%d", idx)
			code, _ := postPayment(t, env.AdapterServer.URL, env.Token, key, env.Bill1ID, 60000)
			codes[idx] = code
		}(i)
	}
	close(start)
	wg.Wait()

	accepted := 0
	conflicts := 0
	for _, c := range codes {
		switch c {
		case http.StatusAccepted:
			accepted++
		case http.StatusConflict:
			conflicts++
		default:
			t.Fatalf("unexpected status code: %d", c)
		}
	}
	if accepted != 1 || conflicts != 1 {
		t.Fatalf("expected 1 accepted (202) and 1 conflict (409), got accepted=%d conflicts=%d", accepted, conflicts)
	}
	if got := env.CountPayments(t); got != 1 {
		t.Fatalf("expected 1 payment record, got %d", got)
	}
	if got := env.CountMockProcesses(t); got != 1 {
		t.Fatalf("expected 1 mock principal process, got %d", got)
	}
}

// TEST 4 — Concurrent callbacks
func Test4_ConcurrentCallbacks(t *testing.T) {
	env := fixtures.Setup(t, 2*time.Second)

	code, raw := postPayment(t, env.AdapterServer.URL, env.Token, "cb-concurrent-1", env.Bill1ID, 60000)
	if code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", code, string(raw))
	}
	var pr paymentResp
	_ = json.Unmarshal(raw, &pr)

	const n = 2
	cbCodes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			evtID := fmt.Sprintf("EVT-CONC-%d", idx)
			c, _ := postSignedCallback(t, env.AdapterServer.URL, env.CallbackSecret, evtID, pr.TransactionID, "FAILED", 60000)
			cbCodes[idx] = c
		}(i)
	}
	close(start)
	wg.Wait()

	for i, c := range cbCodes {
		if c < 200 || c >= 300 {
			t.Fatalf("callback %d expected 2xx, got %d", i, c)
		}
	}

	if got := env.GetPaymentStatus(t, pr.TransactionID); got != "FAILED" {
		t.Fatalf("expected final status FAILED, got %s", got)
	}
	if got := env.CountFinalTransitions(t, pr.TransactionID); got != 1 {
		t.Fatalf("expected 1 final status transition, got %d", got)
	}

	// Subsequent duplicate callback with same eventId still returns 2xx and creates no extra transition.
	dupCode, _ := postSignedCallback(t, env.AdapterServer.URL, env.CallbackSecret, "EVT-CONC-0", pr.TransactionID, "FAILED", 60000)
	if dupCode < 200 || dupCode >= 300 {
		t.Fatalf("duplicate callback expected 2xx, got %d", dupCode)
	}
	if got := env.CountFinalTransitions(t, pr.TransactionID); got != 1 {
		t.Fatalf("expected still 1 final status transition after duplicate callback, got %d", got)
	}
}

// TEST 5 — Callback arrives before HTTP response
func Test5_CallbackArrivesBeforeHTTPResponse(t *testing.T) {
	env := fixtures.Setup(t, 2*time.Second)

	// Delay Mock Principal's PENDING HTTP response by 400ms.
	env.MockService.SetScenario(mocksvc.ScenarioConfig{
		Mode:  mocksvc.ScenarioDelayedResponse,
		Delay: 400 * time.Millisecond,
	})

	type result struct {
		code int
		raw  []byte
	}
	done := make(chan result, 1)
	go func() {
		c, r := postPayment(t, env.AdapterServer.URL, env.Token, "cb-before-resp-1", env.Bill1ID, 60000)
		done <- result{code: c, raw: r}
	}()

	// Wait until Mock Principal has recorded the payment in PostgreSQL.
	var ref string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		payments, err := env.MockRepo.ListAll(context.Background())
		if err == nil {
			for _, p := range payments {
				if p.BillID == env.Bill1ID {
					ref = p.Reference
					break
				}
			}
		}
		if ref != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if ref == "" {
		t.Fatal("timed out waiting for Mock Principal to record payment")
	}

	// Send valid SUCCESS callback BEFORE Mock Principal releases its delayed PENDING HTTP response.
	cbCode, cbRaw := postSignedCallback(t, env.AdapterServer.URL, env.CallbackSecret, "EVT-EARLY-1", ref, "SUCCESS", 60000)
	if cbCode < 200 || cbCode >= 300 {
		t.Fatalf("expected 2xx for early callback, got %d: %s", cbCode, string(cbRaw))
	}

	// Wait for the delayed HTTP response from POST /payments to complete.
	res := <-done
	if res.code != http.StatusAccepted {
		t.Fatalf("expected 202 from POST /payments, got %d: %s", res.code, string(res.raw))
	}

	// Final status must remain SUCCESS; late PENDING response must not overwrite it.
	if got := env.GetPaymentStatus(t, ref); got != "SUCCESS" {
		t.Fatalf("expected final status SUCCESS, got %s", got)
	}
	if got := env.CountFinalTransitions(t, ref); got != 1 {
		t.Fatalf("expected 1 final status transition, got %d", got)
	}
}
