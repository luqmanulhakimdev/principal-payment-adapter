CREATE TABLE IF NOT EXISTS payment_status_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id UUID NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    from_status VARCHAR(32),
    to_status VARCHAR(32) NOT NULL CHECK (to_status IN ('PENDING', 'SUCCESS', 'FAILED')),
    source VARCHAR(64) NOT NULL CHECK (source IN ('API', 'PRINCIPAL_RESPONSE', 'CALLBACK', 'RETRY')),
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_status_history_payment_id ON payment_status_history(payment_id);
