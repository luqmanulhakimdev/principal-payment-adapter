CREATE TABLE IF NOT EXISTS payment_conflicts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id UUID NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    existing_status VARCHAR(32) NOT NULL,
    incoming_status VARCHAR(32) NOT NULL,
    source VARCHAR(64) NOT NULL,
    reference VARCHAR(64) NOT NULL,
    payload JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_conflicts_payment_id ON payment_conflicts(payment_id);
CREATE INDEX IF NOT EXISTS idx_payment_conflicts_reference ON payment_conflicts(reference);
