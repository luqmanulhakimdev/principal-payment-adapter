package pg

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/luqmanul/principal-payment-adapter/internal/domain"
)

// PostgresOutletRepository implements OutletRepository using pgxpool.
type PostgresOutletRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresOutletRepository creates a new PostgresOutletRepository.
func NewPostgresOutletRepository(pool *pgxpool.Pool) *PostgresOutletRepository {
	return &PostgresOutletRepository{pool: pool}
}

// GetByToken retrieves an outlet by its API token.
func (r *PostgresOutletRepository) GetByToken(ctx context.Context, token string) (*domain.Outlet, error) {
	const query = `
		SELECT id, code, name, api_token, created_at, updated_at
		FROM outlets
		WHERE api_token = $1
	`
	var o domain.Outlet
	err := r.pool.QueryRow(ctx, query, token).Scan(
		&o.ID, &o.Code, &o.Name, &o.APIToken, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrUnauthorized
		}
		return nil, err
	}
	return &o, nil
}
