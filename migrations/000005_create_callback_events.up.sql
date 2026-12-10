CREATE TABLE IF NOT EXISTS callback_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id VARCHAR(128) NOT NULL UNIQUE,
    payment_id UUID REFERENCES payments(id) ON DELETE SET NULL,
    reference VARCHAR(64) NOT NULL,
    received_status VARCHAR(32) NOT NULL,
    payload_hash VARCHAR(64) NOT NULL,
    processing_result VARCHAR(64) NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_callback_events_payment_id ON callback_events(payment_id);
CREATE INDEX IF NOT EXISTS idx_callback_events_reference ON callback_events(reference);
