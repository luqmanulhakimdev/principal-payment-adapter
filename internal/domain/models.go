package domain

import (
	"time"

	"github.com/google/uuid"
)

// Payment status constants.
const (
	StatusPending = "PENDING"
	StatusSuccess = "SUCCESS"
	StatusFailed  = "FAILED"
)

// Bill status constants.
const (
	BillStatusUnpaid = "UNPAID"
	BillStatusPaid   = "PAID"
)

// Transition source constants.
const (
	SourceAPI               = "API"
	SourcePrincipalResponse = "PRINCIPAL_RESPONSE"
	SourceCallback          = "CALLBACK"
	SourceRetry             = "RETRY"
)

// IsFinalStatus returns true if the status is terminal (SUCCESS or FAILED).
func IsFinalStatus(status string) bool {
	return status == StatusSuccess || status == StatusFailed
}

// Outlet represents a registered payment channel/outlet.
type Outlet struct {
	ID        uuid.UUID
	Code      string
	Name      string
	APIToken  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Bill represents a payable customer bill belonging to an outlet.
type Bill struct {
	ID           uuid.UUID
	BillID       string
	OutletID     uuid.UUID
	CustomerName string
	Amount       int64
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Payment represents a bill payment transaction.
type Payment struct {
	ID                 uuid.UUID
	Reference          string
	OutletID           uuid.UUID
	BillID             uuid.UUID
	IdempotencyKey     string
	RequestPayloadHash string
	Amount             int64
	Status             string
	PrincipalResponse  []byte
	CreatedAt          time.Time
	UpdatedAt          time.Time
	FinalizedAt        *time.Time
}

// PaymentStatusHistory records an audit entry for a payment status transition.
type PaymentStatusHistory struct {
	ID         uuid.UUID
	PaymentID  uuid.UUID
	FromStatus *string
	ToStatus   string
	Source     string
	Reason     string
	CreatedAt  time.Time
}

// CallbackEvent records a received principal callback event for deduplication.
type CallbackEvent struct {
	ID               uuid.UUID
	EventID          string
	PaymentID        *uuid.UUID
	Reference        string
	ReceivedStatus   string
	PayloadHash      string
	ProcessingResult string
	ReceivedAt       time.Time
}

// PaymentConflict records a conflicting final status received for an already-finalized payment.
type PaymentConflict struct {
	ID             uuid.UUID
	PaymentID      uuid.UUID
	ExistingStatus string
	IncomingStatus string
	Source         string
	Reference      string
	Payload        []byte
	CreatedAt      time.Time
}
