package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/luqmanul/principal-payment-adapter/internal/pkg/security"
	mockrepo "github.com/luqmanul/principal-payment-adapter/mock/repository"
)

// Scenario names for Mock Principal testing.
const (
	ScenarioNormal             = "NORMAL"
	ScenarioImmediateSuccess   = "IMMEDIATE_SUCCESS"
	ScenarioImmediateFailed    = "IMMEDIATE_FAILED"
	ScenarioPending            = "PENDING"
	ScenarioTimeoutAfterRecord = "TIMEOUT_AFTER_RECORD"
	ScenarioDelayedResponse    = "DELAYED_RESPONSE"
)

// ScenarioConfig controls how Mock Principal behaves on POST /principal/payments.
type ScenarioConfig struct {
	Mode              string        `json:"mode"`
	Delay             time.Duration `json:"delay"`
	AfterTimeoutState string        `json:"afterTimeoutStatus"`
	CallbackURL       string        `json:"callbackUrl,omitempty"`
}

// MockService implements Mock Principal business logic and scenario simulation.
type MockService struct {
	repo           *mockrepo.MockRepository
	callbackSecret string
	defaultCBURL   string
	httpClient     *http.Client
	logger         *slog.Logger

	mu       sync.RWMutex
	scenario ScenarioConfig
}

// NewMockService creates a new MockService.
func NewMockService(repo *mockrepo.MockRepository, callbackSecret, defaultCallbackURL string, logger *slog.Logger) *MockService {
	return &MockService{
		repo:           repo,
		callbackSecret: callbackSecret,
		defaultCBURL:   defaultCallbackURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		logger: logger,
		scenario: ScenarioConfig{
			Mode:              ScenarioNormal,
			AfterTimeoutState: "SUCCESS",
		},
	}
}

// SetScenario updates the active mock scenario configuration.
func (s *MockService) SetScenario(cfg ScenarioConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.Mode == "" {
		cfg.Mode = ScenarioNormal
	}
	if cfg.AfterTimeoutState == "" {
		cfg.AfterTimeoutState = "SUCCESS"
	}
	s.scenario = cfg
}

// GetScenario returns the active scenario configuration.
func (s *MockService) GetScenario() ScenarioConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.scenario
}

// ProcessPayment records or retrieves a payment by reference, ensuring each unique reference+payload
// is processed at most once.
func (s *MockService) ProcessPayment(ctx context.Context, reference, billID string, amount int64) (*mockrepo.MockPayment, error) {
	sc := s.GetScenario()

	initialStatus := "PENDING"
	switch sc.Mode {
	case ScenarioImmediateSuccess:
		initialStatus = "SUCCESS"
	case ScenarioImmediateFailed:
		initialStatus = "FAILED"
	case ScenarioTimeoutAfterRecord:
		initialStatus = sc.AfterTimeoutState
	}

	payloadHash := hashMockPayload(reference, billID, amount)
	payment, created, err := s.repo.RecordOrGet(ctx, reference, billID, amount, payloadHash, initialStatus)
	if err != nil {
		return nil, err
	}

	// Only simulate delay/timeout on the first processing attempt (created == true).
	// On retry (created == false), return the existing recorded payment immediately.
	if created && sc.Delay > 0 && (sc.Mode == ScenarioTimeoutAfterRecord || sc.Mode == ScenarioDelayedResponse) {
		s.logger.InfoContext(ctx, "mock principal simulating response delay",
			"reference", reference,
			"mode", sc.Mode,
			"delay_ms", sc.Delay.Milliseconds(),
		)
		timer := time.NewTimer(sc.Delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	return payment, nil
}

// ResolvePayment updates a mock payment's status for testing.
func (s *MockService) ResolvePayment(ctx context.Context, reference, status string) (*mockrepo.MockPayment, error) {
	return s.repo.UpdateStatus(ctx, reference, status)
}

// ListPayments returns all mock payments.
func (s *MockService) ListPayments(ctx context.Context) ([]mockrepo.MockPayment, error) {
	return s.repo.ListAll(ctx)
}

// SendCallback sends a signed HMAC-SHA256 callback to the Adapter (optionally multiple times).
func (s *MockService) SendCallback(ctx context.Context, targetURL, eventID, reference, status string, amount int64, count int) (int, []byte, error) {
	if targetURL == "" {
		sc := s.GetScenario()
		if sc.CallbackURL != "" {
			targetURL = sc.CallbackURL
		} else {
			targetURL = s.defaultCBURL
		}
	}
	if count <= 0 {
		count = 1
	}

	payload, err := json.Marshal(map[string]any{
		"eventId":   eventID,
		"reference": reference,
		"status":    status,
		"amount":    amount,
	})
	if err != nil {
		return 0, nil, err
	}

	sig := security.SignHMACSHA256(s.callbackSecret, payload)

	var lastStatus int
	var lastBody []byte
	for i := 0; i < count; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Signature", sig)

		resp, err := s.httpClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		lastStatus = resp.StatusCode
		lastBody = body
	}

	return lastStatus, lastBody, nil
}

func hashMockPayload(reference, billID string, amount int64) string {
	raw := fmt.Sprintf("reference=%s|billId=%s|amount=%d", reference, billID, amount)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
