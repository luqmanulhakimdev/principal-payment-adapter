package idempotency

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// HashPaymentPayload returns a deterministic SHA-256 hex digest for the payment request fields.
func HashPaymentPayload(billID string, amount int64) string {
	canonical := fmt.Sprintf("billId=%s|amount=%d", billID, amount)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// HashRawBytes returns a SHA-256 hex digest of raw bytes.
func HashRawBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
