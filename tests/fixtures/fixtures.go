package fixtures

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/luqmanul/principal-payment-adapter/internal/handler"
	httprepo "github.com/luqmanul/principal-payment-adapter/internal/repositories/http"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories/pg"
	"github.com/luqmanul/principal-payment-adapter/internal/services"

	mockhandler "github.com/luqmanul/principal-payment-adapter/mock/handler"
	mockrepo "github.com/luqmanul/principal-payment-adapter/mock/repository"
	mocksvc "github.com/luqmanul/principal-payment-adapter/mock/service"
)

const DefaultCallbackSecret = "test-callback-secret"

// TestEnv holds isolated HTTP servers, database pool, and outlet/bill fixtures for a single test.
type TestEnv struct {
	Pool           *pgxpool.Pool
	AdapterServer  *httptest.Server
	MockServer     *httptest.Server
	MockService    *mocksvc.MockService
	MockRepo       *mockrepo.MockRepository
	CallbackSecret string

	OutletID uuid.UUID
	Outlet   string
	Token    string
	Bill1ID  string
	Bill2ID  string
	Bill1PK  uuid.UUID
	Bill2PK  uuid.UUID
}

// Setup creates an isolated outlet with two unpaid Rp60,000 bills and starts both HTTP servers.
func Setup(t *testing.T, principalTimeout time.Duration) *TestEnv {
	t.Helper()

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:postgres@localhost:5432/payment_db?sslmode=disable"
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping postgres: %v", err)
	}

	discardLogger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	mockRepo := mockrepo.NewMockRepository(pool)
	mockService := mocksvc.NewMockService(mockRepo, DefaultCallbackSecret, "", discardLogger)
	mockHandler := mockhandler.NewMockHandler(mockService, discardLogger)
	mockServer := httptest.NewServer(mockhandler.NewRouter(mockHandler))

	outletRepo := pg.NewPostgresOutletRepository(pool)
	billRepo := pg.NewPostgresBillRepository(pool)
	paymentRepo := pg.NewPostgresPaymentRepository(pool)

	principalClient := httprepo.NewHTTPClient(mockServer.URL, principalTimeout)
	paymentService := services.NewPaymentService(billRepo, paymentRepo, principalClient, discardLogger)
	callbackService := services.NewCallbackService(paymentRepo, DefaultCallbackSecret, discardLogger)

	paymentHandler := handler.NewPaymentHandler(paymentService, discardLogger)
	callbackHandler := handler.NewCallbackHandler(callbackService, discardLogger)
	adapterServer := httptest.NewServer(handler.NewRouter(outletRepo, paymentHandler, callbackHandler, discardLogger))

	suffix := strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:8])
	outletCode := "OUTLET-" + suffix
	token := "token-" + suffix
	bill1 := fmt.Sprintf("BILL-%s-1", suffix)
	bill2 := fmt.Sprintf("BILL-%s-2", suffix)

	var outletID, bill1PK, bill2PK uuid.UUID
	err = pool.QueryRow(ctx,
		`INSERT INTO outlets (code, name, api_token) VALUES ($1, $2, $3) RETURNING id`,
		outletCode, "Test Outlet "+suffix, token,
	).Scan(&outletID)
	if err != nil {
		t.Fatalf("insert test outlet: %v", err)
	}

	err = pool.QueryRow(ctx,
		`INSERT INTO bills (bill_id, outlet_id, customer_name, amount, status) VALUES ($1, $2, 'Customer 1', 60000, 'UNPAID') RETURNING id`,
		bill1, outletID,
	).Scan(&bill1PK)
	if err != nil {
		t.Fatalf("insert bill1: %v", err)
	}

	err = pool.QueryRow(ctx,
		`INSERT INTO bills (bill_id, outlet_id, customer_name, amount, status) VALUES ($1, $2, 'Customer 2', 60000, 'UNPAID') RETURNING id`,
		bill2, outletID,
	).Scan(&bill2PK)
	if err != nil {
		t.Fatalf("insert bill2: %v", err)
	}

	env := &TestEnv{
		Pool:           pool,
		AdapterServer:  adapterServer,
		MockServer:     mockServer,
		MockService:    mockService,
		MockRepo:       mockRepo,
		CallbackSecret: DefaultCallbackSecret,
		OutletID:       outletID,
		Outlet:         outletCode,
		Token:          token,
		Bill1ID:        bill1,
		Bill2ID:        bill2,
		Bill1PK:        bill1PK,
		Bill2PK:        bill2PK,
	}

	t.Cleanup(func() {
		adapterServer.Close()
		mockServer.Close()
		cleanCtx := context.Background()
		_, _ = pool.Exec(cleanCtx, `DELETE FROM mock_principal_payments WHERE bill_id IN ($1, $2)`, bill1, bill2)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM callback_events WHERE payment_id IN (SELECT id FROM payments WHERE outlet_id = $1)`, outletID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM payment_conflicts WHERE payment_id IN (SELECT id FROM payments WHERE outlet_id = $1)`, outletID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM payment_status_history WHERE payment_id IN (SELECT id FROM payments WHERE outlet_id = $1)`, outletID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM payments WHERE outlet_id = $1`, outletID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM bills WHERE outlet_id = $1`, outletID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM outlets WHERE id = $1`, outletID)
		pool.Close()
	})

	return env
}

// CountPayments returns the number of payment rows for this test's outlet.
func (e *TestEnv) CountPayments(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM payments WHERE outlet_id = $1`, e.OutletID).Scan(&n); err != nil {
		t.Fatalf("count payments: %v", err)
	}
	return n
}

// CountMockProcesses returns the sum of process_count in mock_principal_payments for this test's bills.
func (e *TestEnv) CountMockProcesses(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(context.Background(),
		`SELECT COALESCE(SUM(process_count), 0) FROM mock_principal_payments WHERE bill_id IN ($1, $2)`,
		e.Bill1ID, e.Bill2ID,
	).Scan(&n); err != nil {
		t.Fatalf("count mock processes: %v", err)
	}
	return n
}

// CountFinalTransitions returns the number of status history rows moving to SUCCESS or FAILED for a reference.
func (e *TestEnv) CountFinalTransitions(t *testing.T, reference string) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM payment_status_history h
		 JOIN payments p ON p.id = h.payment_id
		 WHERE p.reference = $1 AND h.to_status IN ('SUCCESS', 'FAILED')`,
		reference,
	).Scan(&n); err != nil {
		t.Fatalf("count final transitions: %v", err)
	}
	return n
}

// GetPaymentStatus returns the current payment status from PostgreSQL.
func (e *TestEnv) GetPaymentStatus(t *testing.T, reference string) string {
	t.Helper()
	var status string
	if err := e.Pool.QueryRow(context.Background(), `SELECT status FROM payments WHERE reference = $1`, reference).Scan(&status); err != nil {
		t.Fatalf("get payment status: %v", err)
	}
	return status
}

// CountConflicts returns the number of payment_conflicts rows for a reference.
func (e *TestEnv) CountConflicts(t *testing.T, reference string) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM payment_conflicts WHERE reference = $1`, reference).Scan(&n); err != nil {
		t.Fatalf("count conflicts: %v", err)
	}
	return n
}
