package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgUniqueViolation = "23505"

var (
	ErrMockPayloadMismatch = errors.New("mock principal: reference exists with different payload")
	ErrMockNotFound        = errors.New("mock principal: payment not found")
)

// MockPayment represents a payment recorded by the Mock Principal in PostgreSQL.
type MockPayment struct {
	ID           uuid.UUID `json:"id"`
	Reference    string    `json:"reference"`
	BillID       string    `json:"billId"`
	Amount       int64     `json:"amount"`
	PayloadHash  string    `json:"payloadHash"`
	Status       string    `json:"status"`
	ProcessCount int       `json:"processCount"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// MockRepository persists Mock Principal payment records in PostgreSQL.
type MockRepository struct {
	pool *pgxpool.Pool
}

// NewMockRepository creates a new MockRepository.
func NewMockRepository(pool *pgxpool.Pool) *MockRepository {
	return &MockRepository{pool: pool}
}

// RecordOrGet atomically inserts a new mock payment with process_count=1 or returns the existing one
// if the reference and payload_hash match. If payload_hash differs, it returns ErrMockPayloadMismatch.
func (r *MockRepository) RecordOrGet(ctx context.Context, reference, billID string, amount int64, payloadHash, initialStatus string) (*MockPayment, bool, error) {
	const insertQuery = `
		INSERT INTO mock_principal_payments (reference, bill_id, amount, payload_hash, status, process_count)
		VALUES ($1, $2, $3, $4, $5, 1)
		RETURNING id, reference, bill_id, amount, payload_hash, status, process_count, created_at, updated_at
	`
	var p MockPayment
	err := r.pool.QueryRow(ctx, insertQuery, reference, billID, amount, payloadHash, initialStatus).Scan(
		&p.ID, &p.Reference, &p.BillID, &p.Amount, &p.PayloadHash, &p.Status, &p.ProcessCount, &p.CreatedAt, &p.UpdatedAt,
	)
	if err == nil {
		return &p, true, nil
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		existing, getErr := r.GetByReference(ctx, reference)
		if getErr != nil {
			return nil, false, getErr
		}
		if existing.PayloadHash != payloadHash {
			return nil, false, ErrMockPayloadMismatch
		}
		return existing, false, nil
	}
	return nil, false, err
}

// GetByReference retrieves a mock payment by reference.
func (r *MockRepository) GetByReference(ctx context.Context, reference string) (*MockPayment, error) {
	const query = `
		SELECT id, reference, bill_id, amount, payload_hash, status, process_count, created_at, updated_at
		FROM mock_principal_payments
		WHERE reference = $1
	`
	var p MockPayment
	err := r.pool.QueryRow(ctx, query, reference).Scan(
		&p.ID, &p.Reference, &p.BillID, &p.Amount, &p.PayloadHash, &p.Status, &p.ProcessCount, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMockNotFound
		}
		return nil, err
	}
	return &p, nil
}

// UpdateStatus updates the status of an existing mock payment.
func (r *MockRepository) UpdateStatus(ctx context.Context, reference, status string) (*MockPayment, error) {
	const query = `
		UPDATE mock_principal_payments
		SET status = $1, updated_at = NOW()
		WHERE reference = $2
		RETURNING id, reference, bill_id, amount, payload_hash, status, process_count, created_at, updated_at
	`
	var p MockPayment
	err := r.pool.QueryRow(ctx, query, status, reference).Scan(
		&p.ID, &p.Reference, &p.BillID, &p.Amount, &p.PayloadHash, &p.Status, &p.ProcessCount, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMockNotFound
		}
		return nil, err
	}
	return &p, nil
}

// ListAll returns all mock payments ordered by creation time descending.
func (r *MockRepository) ListAll(ctx context.Context) ([]MockPayment, error) {
	const query = `
		SELECT id, reference, bill_id, amount, payload_hash, status, process_count, created_at, updated_at
		FROM mock_principal_payments
		ORDER BY created_at DESC
	`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []MockPayment
	for rows.Next() {
		var p MockPayment
		if err := rows.Scan(
			&p.ID, &p.Reference, &p.BillID, &p.Amount, &p.PayloadHash, &p.Status, &p.ProcessCount, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}
