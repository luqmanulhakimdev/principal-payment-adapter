# API Reference — Principal Payment Adapter

## Payment Adapter (`:8080`)

### `GET /healthz`
Health check endpoint.
- **200 OK**: `{"status": "ok"}`

### `POST /payments`
Initiates a bill payment.

**Headers:**
- `Authorization: Bearer <API_TOKEN>` (required)
- `Idempotency-Key: <string>` (required)
- `Content-Type: application/json`

**Request Body:**
```json
{
  "billId": "BILL-001",
  "amount": 60000
}
```

**Responses:**
- `202 Accepted`: Payment accepted (`{"transactionId": "TRX-...", "status": "PENDING"}`)
- `400 Bad Request`: Missing `Idempotency-Key`, invalid JSON, non-positive amount, or amount mismatch (`INVALID_AMOUNT`, `MISSING_IDEMPOTENCY_KEY`, `INVALID_REQUEST`)
- `401 Unauthorized`: Missing or invalid Bearer token (`UNAUTHORIZED`)
- `403 Forbidden`: Bill belongs to a different outlet (`BILL_FORBIDDEN`)
- `404 Not Found`: Bill does not exist (`BILL_NOT_FOUND`)
- `409 Conflict`: Idempotency key reused with different payload (`IDEMPOTENCY_CONFLICT`) or bill already reserved (`BILL_ALREADY_RESERVED`)
- `502 Bad Gateway`: Principal returned an unexpected error (`PRINCIPAL_ERROR`)
- `504 Gateway Timeout`: Principal timed out; transaction remains `PENDING` in PostgreSQL (`PRINCIPAL_TIMEOUT`)

### `POST /internal/payments/{transactionId}/retry`
Internal/operational endpoint to retry a `PENDING` payment using its original `reference`, `billId`, and `amount`.

**Responses:**
- `200 OK`: `{"transactionId": "TRX-...", "status": "PENDING|SUCCESS|FAILED"}`
- `404 Not Found`: Payment not found (`PAYMENT_NOT_FOUND`)
- `502 Bad Gateway` / `504 Gateway Timeout`: Principal error/timeout (payment remains `PENDING`)

### `POST /callbacks/principal`
Webhook endpoint for Principal final status notifications.

**Headers:**
- `X-Signature: <hex-hmac-sha256>` (required, computed over raw HTTP request body bytes)
- `Content-Type: application/json`

**Request Body:**
```json
{
  "eventId": "EVT-001",
  "reference": "TRX-...",
  "status": "SUCCESS",
  "amount": 60000
}
```
Only `SUCCESS` and `FAILED` are accepted.

**Responses:**
- `200 OK`: Callback processed (including idempotent duplicates and recorded conflicts)
- `401 Unauthorized`: Invalid or missing `X-Signature` (`INVALID_SIGNATURE`)
- `404 Not Found`: Unknown payment `reference` (`PAYMENT_NOT_FOUND`)
- `422 Unprocessable Entity`: Invalid payload or amount mismatch (`INVALID_CALLBACK`, `AMOUNT_MISMATCH`)

---

## Mock Principal (`:8081`)

### `POST /principal/payments`
Processes a payment request from the Adapter, deduplicating by `reference` in PostgreSQL.

### Development-Only Admin Endpoints (`/mock/admin/*`)
> **Warning:** These endpoints are for local development and automated testing only and must not be exposed in production.

- `POST /mock/admin/scenario`: Configure active simulation mode (`NORMAL`, `IMMEDIATE_SUCCESS`, `IMMEDIATE_FAILED`, `PENDING`, `TIMEOUT_AFTER_RECORD`, `DELAYED_RESPONSE`), `delayMs`, `afterTimeoutStatus`, and `callbackUrl`.
- `POST /mock/admin/payments/{reference}/resolve`: Manually update a mock payment's status (`PENDING`, `SUCCESS`, `FAILED`).
- `POST /mock/admin/callbacks/send`: Sign and send a callback (`eventId`, `reference`, `status`, `amount`, `count`) to the Adapter.
- `GET /mock/admin/payments`: List all mock payment records and their `processCount`.
