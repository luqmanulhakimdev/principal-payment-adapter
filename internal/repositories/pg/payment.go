package pg

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/luqmanul/principal-payment-adapter/internal/domain"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories"
)

const pgUniqueViolation = "23505"

// PostgresPaymentRepository implements PaymentRepository using PostgreSQL transactions and constraints.
type PostgresPaymentRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresPaymentRepository creates a new PostgresPaymentRepository.
func NewPostgresPaymentRepository(pool *pgxpool.Pool) *PostgresPaymentRepository {
	return &PostgresPaymentRepository{pool: pool}
}

// CreateOrGetIdempotent atomically inserts a new PENDING payment or resolves an existing one
// when a unique constraint conflict occurs on (outlet_id, idempotency_key) or (outlet_id, bill_id).
func (r *PostgresPaymentRepository) CreateOrGetIdempotent(ctx context.Context, params repositories.CreatePaymentParams) (*domain.Payment, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const insertPayment = `
		INSERT INTO payments (
			reference, outlet_id, bill_id, idempotency_key, request_payload_hash, amount, status
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, reference, outlet_id, bill_id, idempotency_key, request_payload_hash,
		          amount, status, principal_response, created_at, updated_at, finalized_at
	`
	var p domain.Payment
	err = tx.QueryRow(ctx, insertPayment,
		params.Reference,
		params.OutletID,
		params.BillID,
		params.IdempotencyKey,
		params.RequestPayloadHash,
		params.Amount,
		domain.StatusPending,
	).Scan(
		&p.ID, &p.Reference, &p.OutletID, &p.BillID, &p.IdempotencyKey, &p.RequestPayloadHash,
		&p.Amount, &p.Status, &p.PrincipalResponse, &p.CreatedAt, &p.UpdatedAt, &p.FinalizedAt,
	)

	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			_ = tx.Rollback(ctx)
			return r.resolveUniqueConflict(ctx, params)
		}
		return nil, false, err
	}

	// Record initial PENDING status transition in the same atomic transaction.
	const insertHistory = `
		INSERT INTO payment_status_history (payment_id, from_status, to_status, source, reason)
		VALUES ($1, NULL, $2, $3, $4)
	`
	if _, err := tx.Exec(ctx, insertHistory, p.ID, domain.StatusPending, domain.SourceAPI, "Payment accepted"); err != nil {
		return nil, false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return &p, true, nil
}

func (r *PostgresPaymentRepository) resolveUniqueConflict(ctx context.Context, params repositories.CreatePaymentParams) (*domain.Payment, bool, error) {
	const selectByKey = `
		SELECT id, reference, outlet_id, bill_id, idempotency_key, request_payload_hash,
		       amount, status, principal_response, created_at, updated_at, finalized_at
		FROM payments
		WHERE outlet_id = $1 AND idempotency_key = $2
	`
	var existing domain.Payment
	err := r.pool.QueryRow(ctx, selectByKey, params.OutletID, params.IdempotencyKey).Scan(
		&existing.ID, &existing.Reference, &existing.OutletID, &existing.BillID, &existing.IdempotencyKey,
		&existing.RequestPayloadHash, &existing.Amount, &existing.Status, &existing.PrincipalResponse,
		&existing.CreatedAt, &existing.UpdatedAt, &existing.FinalizedAt,
	)
	if err == nil {
		if existing.RequestPayloadHash == params.RequestPayloadHash {
			return &existing, false, nil
		}
		return nil, false, domain.ErrIdempotencyConflict
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// Conflict was on (outlet_id, bill_id) with a different idempotency_key.
		return nil, false, domain.ErrBillAlreadyReserved
	}
	return nil, false, err
}

// GetByReference retrieves a payment by its unique transaction reference.
func (r *PostgresPaymentRepository) GetByReference(ctx context.Context, reference string) (*domain.Payment, error) {
	const query = `
		SELECT id, reference, outlet_id, bill_id, idempotency_key, request_payload_hash,
		       amount, status, principal_response, created_at, updated_at, finalized_at
		FROM payments
		WHERE reference = $1
	`
	var p domain.Payment
	err := r.pool.QueryRow(ctx, query, reference).Scan(
		&p.ID, &p.Reference, &p.OutletID, &p.BillID, &p.IdempotencyKey, &p.RequestPayloadHash,
		&p.Amount, &p.Status, &p.PrincipalResponse, &p.CreatedAt, &p.UpdatedAt, &p.FinalizedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrPaymentNotFound
		}
		return nil, err
	}
	return &p, nil
}

// ApplyStatusTransition locks the payment row and applies an atomic state machine transition.
func (r *PostgresPaymentRepository) ApplyStatusTransition(ctx context.Context, params repositories.StatusTransitionParams) (*repositories.TransitionResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const lockQuery = `
		SELECT id, reference, outlet_id, bill_id, idempotency_key, request_payload_hash,
		       amount, status, principal_response, created_at, updated_at, finalized_at
		FROM payments
		WHERE id = $1
		FOR UPDATE
	`
	var current domain.Payment
	err = tx.QueryRow(ctx, lockQuery, params.PaymentID).Scan(
		&current.ID, &current.Reference, &current.OutletID, &current.BillID, &current.IdempotencyKey,
		&current.RequestPayloadHash, &current.Amount, &current.Status, &current.PrincipalResponse,
		&current.CreatedAt, &current.UpdatedAt, &current.FinalizedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrPaymentNotFound
		}
		return nil, err
	}

	res, err := applyLockedTransition(ctx, tx, &current, params)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

// ProcessCallback atomically validates payment existence/amount, deduplicates by event_id,
// and applies the final status transition under a row lock.
func (r *PostgresPaymentRepository) ProcessCallback(ctx context.Context, params repositories.ProcessCallbackParams) (*repositories.CallbackProcessResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const lockByRef = `
		SELECT id, reference, outlet_id, bill_id, idempotency_key, request_payload_hash,
		       amount, status, principal_response, created_at, updated_at, finalized_at
		FROM payments
		WHERE reference = $1
		FOR UPDATE
	`
	var current domain.Payment
	err = tx.QueryRow(ctx, lockByRef, params.Reference).Scan(
		&current.ID, &current.Reference, &current.OutletID, &current.BillID, &current.IdempotencyKey,
		&current.RequestPayloadHash, &current.Amount, &current.Status, &current.PrincipalResponse,
		&current.CreatedAt, &current.UpdatedAt, &current.FinalizedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrPaymentNotFound
		}
		return nil, err
	}

	if current.Amount != params.Amount {
		return nil, domain.ErrCallbackAmountMismatch
	}

	const insertEvent = `
		INSERT INTO callback_events (event_id, payment_id, reference, received_status, payload_hash, processing_result)
		VALUES ($1, $2, $3, $4, $5, 'PROCESSING')
		ON CONFLICT (event_id) DO NOTHING
		RETURNING id
	`
	var eventUUID uuid.UUID
	err = tx.QueryRow(ctx, insertEvent,
		params.EventID, current.ID, params.Reference, params.Status, params.PayloadHash,
	).Scan(&eventUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Duplicate event_id delivery: return 2xx without modifying payment.
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return nil, commitErr
			}
			return &repositories.CallbackProcessResult{
				Payment:   &current,
				Duplicate: true,
			}, nil
		}
		return nil, err
	}

	tRes, err := applyLockedTransition(ctx, tx, &current, repositories.StatusTransitionParams{
		PaymentID:    current.ID,
		TargetStatus: params.Status,
		Source:       domain.SourceCallback,
		Reason:       "Principal callback " + params.EventID,
		RawPayload:   params.RawPayload,
	})
	if err != nil {
		return nil, err
	}

	procResult := "IDEMPOTENT"
	if tRes.Applied {
		procResult = "APPLIED"
	} else if tRes.Conflict {
		procResult = "CONFLICT_RECORDED"
	}

	if _, err := tx.Exec(ctx, `UPDATE callback_events SET processing_result = $1 WHERE id = $2`, procResult, eventUUID); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &repositories.CallbackProcessResult{
		Payment:  tRes.Payment,
		Applied:  tRes.Applied,
		Conflict: tRes.Conflict,
	}, nil
}

func applyLockedTransition(ctx context.Context, tx pgx.Tx, current *domain.Payment, params repositories.StatusTransitionParams) (*repositories.TransitionResult, error) {
	// Terminal statuses can never be overwritten.
	if domain.IsFinalStatus(current.Status) {
		if params.TargetStatus == domain.StatusPending {
			// Late PENDING response must never overwrite SUCCESS or FAILED.
			return &repositories.TransitionResult{Payment: current, Idempotent: true}, nil
		}
		if params.TargetStatus == current.Status {
			return &repositories.TransitionResult{Payment: current, Idempotent: true}, nil
		}

		// Conflicting final status: preserve existing status and record in payment_conflicts.
		const insertConflict = `
			INSERT INTO payment_conflicts (payment_id, existing_status, incoming_status, source, reference, payload)
			VALUES ($1, $2, $3, $4, $5, $6)
		`
		var payloadJSON interface{}
		if len(params.RawPayload) > 0 {
			payloadJSON = string(params.RawPayload)
		}
		if _, err := tx.Exec(ctx, insertConflict,
			current.ID, current.Status, params.TargetStatus, params.Source, current.Reference, payloadJSON,
		); err != nil {
			return nil, err
		}
		return &repositories.TransitionResult{Payment: current, Conflict: true}, nil
	}

	// Current status is PENDING.
	if params.TargetStatus == domain.StatusPending {
		if len(params.PrincipalResponse) > 0 {
			const updateResp = `
				UPDATE payments
				SET principal_response = $1, updated_at = NOW()
				WHERE id = $2
				RETURNING updated_at, principal_response
			`
			_ = tx.QueryRow(ctx, updateResp, string(params.PrincipalResponse), current.ID).Scan(&current.UpdatedAt, &current.PrincipalResponse)
		}
		return &repositories.TransitionResult{Payment: current}, nil
	}

	// Transition PENDING -> SUCCESS or FAILED.
	const updatePayment = `
		UPDATE payments
		SET status = $1,
		    finalized_at = NOW(),
		    updated_at = NOW(),
		    principal_response = COALESCE($2, principal_response)
		WHERE id = $3
		RETURNING status, updated_at, finalized_at, principal_response
	`
	var respArg interface{}
	if len(params.PrincipalResponse) > 0 {
		respArg = string(params.PrincipalResponse)
	}
	err := tx.QueryRow(ctx, updatePayment, params.TargetStatus, respArg, current.ID).Scan(
		&current.Status, &current.UpdatedAt, &current.FinalizedAt, &current.PrincipalResponse,
	)
	if err != nil {
		return nil, err
	}

	const insertHistory = `
		INSERT INTO payment_status_history (payment_id, from_status, to_status, source, reason)
		VALUES ($1, $2, $3, $4, $5)
	`
	if _, err := tx.Exec(ctx, insertHistory,
		current.ID, domain.StatusPending, params.TargetStatus, params.Source, params.Reason,
	); err != nil {
		return nil, err
	}

	if params.TargetStatus == domain.StatusSuccess {
		const markBillPaid = `
			UPDATE bills SET status = $1, updated_at = NOW() WHERE id = $2
		`
		if _, err := tx.Exec(ctx, markBillPaid, domain.BillStatusPaid, current.BillID); err != nil {
			return nil, err
		}
	}

	return &repositories.TransitionResult{Payment: current, Applied: true}, nil
}
