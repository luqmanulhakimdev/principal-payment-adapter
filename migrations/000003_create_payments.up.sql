CREATE TABLE IF NOT EXISTS payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reference VARCHAR(64) NOT NULL UNIQUE,
    outlet_id UUID NOT NULL REFERENCES outlets(id) ON DELETE RESTRICT,
    bill_id UUID NOT NULL REFERENCES bills(id) ON DELETE RESTRICT,
    idempotency_key VARCHAR(255) NOT NULL,
    request_payload_hash VARCHAR(64) NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0),
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'SUCCESS', 'FAILED')),
    principal_response JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finalized_at TIMESTAMPTZ,
    CONSTRAINT uq_payments_outlet_idempotency UNIQUE (outlet_id, idempotency_key),
    CONSTRAINT uq_payments_outlet_bill UNIQUE (outlet_id, bill_id)
);

CREATE INDEX IF NOT EXISTS idx_payments_status ON payments(status);
CREATE INDEX IF NOT EXISTS idx_payments_bill_id ON payments(bill_id);
