package pg

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/luqmanul/principal-payment-adapter/internal/domain"
)

// PostgresBillRepository implements BillRepository using pgxpool.
type PostgresBillRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresBillRepository creates a new PostgresBillRepository.
func NewPostgresBillRepository(pool *pgxpool.Pool) *PostgresBillRepository {
	return &PostgresBillRepository{pool: pool}
}

// GetByBillID retrieves a bill by its business bill_id.
func (r *PostgresBillRepository) GetByBillID(ctx context.Context, billID string) (*domain.Bill, error) {
	const query = `
		SELECT id, bill_id, outlet_id, customer_name, amount, status, created_at, updated_at
		FROM bills
		WHERE bill_id = $1
	`
	var b domain.Bill
	err := r.pool.QueryRow(ctx, query, billID).Scan(
		&b.ID, &b.BillID, &b.OutletID, &b.CustomerName, &b.Amount, &b.Status, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrBillNotFound
		}
		return nil, err
	}
	return &b, nil
}

// GetByID retrieves a bill by its UUID primary key.
func (r *PostgresBillRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Bill, error) {
	const query = `
		SELECT id, bill_id, outlet_id, customer_name, amount, status, created_at, updated_at
		FROM bills
		WHERE id = $1
	`
	var b domain.Bill
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&b.ID, &b.BillID, &b.OutletID, &b.CustomerName, &b.Amount, &b.Status, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrBillNotFound
		}
		return nil, err
	}
	return &b, nil
}
