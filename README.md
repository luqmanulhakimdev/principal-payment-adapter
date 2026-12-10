# Principal Payment Adapter

A production-minded Go backend service implementing a **Bill Payment Integration** between a payment **Channel**, a **Payment Adapter**, and a **Mock Principal** over HTTP/JSON with PostgreSQL-backed concurrency-safe idempotency, retry orchestration, and HMAC-SHA256 callback verification.

---

## 1. Project Overview

The system models a three-party bill payment flow:
1. **Channel**: Submits authenticated bill payment requests (`POST /payments`) with an `Idempotency-Key`.
2. **Payment Adapter**: Validates outlet credentials, bill ownership, and integer rupiah amounts; enforces PostgreSQL-backed idempotency and single-payment-per-bill guarantees; orchestrates Principal HTTP calls and retries; and processes signed Principal callbacks.
3. **Mock Principal**: Simulates an external payment provider over HTTP (`:8081`), persists payment records in PostgreSQL with `reference` deduplication, and supports configurable timeout, delay, and callback delivery scenarios.

## 2. Business Requirements

- A bill can only have one accepted payment transaction.
- Every payment request requires an `Idempotency-Key`, scoped per outlet.
- Same `Idempotency-Key` + same payload returns the existing `transactionId` and status.
- Same `Idempotency-Key` + different payload returns `HTTP 409`.
- Different `Idempotency-Key` for an already reserved bill returns `HTTP 409`.
- Initial transaction status is `PENDING` (with an initial `payment_status_history` entry).
- Retries reuse the original `reference`, `billId`, and `amount`.
- Mock Principal processes a given `reference` + payload at most once.
- Callbacks are authenticated via `X-Signature` (`HMAC-SHA256` over raw request body bytes).
- Duplicate valid callbacks return `HTTP 2xx`.
- Final statuses (`SUCCESS`, `FAILED`) cannot be overwritten; conflicting final results are recorded in `payment_conflicts`.

## 3. Architecture

Implemented as a **Modular Monolith** with strict separation between HTTP handlers, domain services, PostgreSQL repositories, and the Principal HTTP client. See [docs/architecture.md](docs/architecture.md) for detailed transaction boundaries and Mermaid sequence diagrams.

## 4. Technology Stack

- **Language**: Go 1.27 (`crypto/hmac`, `crypto/sha256`, `log/slog`, `testing`, `net/http/httptest`)
- **Router**: `github.com/go-chi/chi/v5`
- **Database**: PostgreSQL 16 + `github.com/jackc/pgx/v5` (`pgxpool`)
- **Migrations**: `github.com/golang-migrate/migrate/v4`
- **Containers**: Docker & Docker Compose

## 5. Folder Structure

```text
principal-payment-adapter/
├── cmd/
│   ├── api/main.go               # Payment Adapter HTTP server
│   ├── migrate/main.go           # Database migration & seed runner
│   └── mock-principal/main.go    # Mock Principal HTTP server
├── internal/
│   ├── config/                   # Environment configuration & validation
│   ├── domain/                   # Domain models & typed errors
│   ├── handler/                  # Chi router & HTTP handlers
│   ├── middleware/               # Bearer auth & request logging
│   ├── pkg/
│   │   ├── idempotency/          # Deterministic payload hashing
│   │   ├── logger/               # Structured JSON slog setup
│   │   └── security/             # Constant-time HMAC-SHA256 helpers
│   ├── repositories/
│   │   ├── http/                 # HTTP client for Mock Principal
│   │   └── pg/                   # PostgreSQL transactions & row locking
│   └── services/                 # Payment, retry, & callback orchestration
├── migrations/                   # SQL up/down migrations (000001..000007)
├── mock/
│   ├── handler/                  # Mock Principal & /mock/admin/* endpoints
│   ├── repository/               # Mock Principal PostgreSQL persistence
│   └── service/                  # Scenario simulation & callback sender
├── scripts/
│   ├── migrate.sh
│   ├── seed.sql
│   └── test.sh
├── tests/
│   ├── concurrency/              # Concurrent HTTP + DB tests
│   ├── fixtures/                 # Isolated per-test outlet/bill fixtures
│   └── integration/              # Timeout, invalid/conflict callback, validation tests
├── docs/
│   ├── api.md
│   └── architecture.md
├── .env.example
├── Dockerfile
├── docker-compose.yml
└── Makefile
```

## 6. Database Schema

All monetary values use `BIGINT` integer rupiah (no floating-point types).

- `outlets`: `id`, `code` (UNIQUE), `name`, `api_token` (UNIQUE), timestamps.
- `bills`: `id`, `bill_id` (UNIQUE), `outlet_id` (FK), `customer_name`, `amount` (`BIGINT > 0`), `status` (`UNPAID` | `PAID`).
- `payments`: `id`, `reference` (UNIQUE), `outlet_id` (FK), `bill_id` (FK), `idempotency_key`, `request_payload_hash`, `amount`, `status` (`PENDING` | `SUCCESS` | `FAILED`), `principal_response` (`JSONB`), `finalized_at`, with `UNIQUE(outlet_id, idempotency_key)` and `UNIQUE(outlet_id, bill_id)`.
- `payment_status_history`: `id`, `payment_id` (FK), `from_status`, `to_status`, `source` (`API` | `PRINCIPAL_RESPONSE` | `CALLBACK` | `RETRY`), `reason`, `created_at`.
- `callback_events`: `id`, `event_id` (UNIQUE), `payment_id` (FK), `reference`, `received_status`, `payload_hash`, `processing_result`, `received_at`.
- `payment_conflicts`: `id`, `payment_id` (FK), `existing_status`, `incoming_status`, `source`, `reference`, `payload` (`JSONB`), `created_at`.
- `mock_principal_payments`: `id`, `reference` (UNIQUE), `bill_id`, `amount`, `payload_hash`, `status`, `process_count`, timestamps.

## 7. Environment Setup

Copy `.env.example` to `.env` and adjust values if needed:

```bash
cp .env.example .env
```

Required variables: `DATABASE_URL`, `CALLBACK_SECRET` (plus `APP_PORT`, `MOCK_PRINCIPAL_PORT`, `MOCK_DATABASE_URL`, `PRINCIPAL_BASE_URL`, `PRINCIPAL_TIMEOUT`, `LOG_LEVEL`).

## 8. Migration & Seed Instructions

```bash
make migrate-up
make seed
```

To roll back migrations:
```bash
make migrate-down
```

Seed data creates `OUTLET-001` (`test-token-001`) with `BILL-001` (Rp60,000, `UNPAID`) and `BILL-002` (Rp60,000, `UNPAID`).

## 9. Running the Services

### Using Docker Compose (Recommended)
```bash
docker compose up --build
```
This starts PostgreSQL, runs migrations and seed data automatically, starts Mock Principal on `:8081`, and starts Payment Adapter on `:8080`.

### Locally without Docker for Go services
```bash
make run
```
Or in separate terminals:
```bash
go run ./cmd/mock-principal
go run ./cmd/api
```

## 10. API Endpoints & Example `curl` Commands

Full API documentation is in [docs/api.md](docs/api.md).

### Create Payment
```bash
curl -s -X POST http://localhost:8080/payments \
  -H "Authorization: Bearer test-token-001" \
  -H "Idempotency-Key: pay-001" \
  -H "Content-Type: application/json" \
  -d '{"billId":"BILL-001","amount":60000}'
```

### Retry a Pending Payment
```bash
curl -s -X POST http://localhost:8080/internal/payments/TRX-XXXXXXXXXXXX/retry
```

### Send a Signed Callback via Mock Principal Admin (Dev Only)
```bash
curl -s -X POST http://localhost:8081/mock/admin/callbacks/send \
  -H "Content-Type: application/json" \
  -d '{"eventId":"EVT-001","reference":"TRX-XXXXXXXXXXXX","status":"SUCCESS","amount":60000,"count":1}'
```

## 11. How Does the System Prevent Duplicate Payments Under Concurrent Requests?

1. **Unique Database Constraints**: `payments` enforces both `UNIQUE(outlet_id, idempotency_key)` and `UNIQUE(outlet_id, bill_id)`. No in-memory mutex is relied upon.
2. **Database Transaction Boundaries**: `CreateOrGetIdempotent` wraps the `INSERT INTO payments` and initial `PENDING` `payment_status_history` insert in a single PostgreSQL transaction.
3. **Handling Unique Constraint Violations (`23505`)**:
   - If two concurrent requests arrive with the same `(outlet_id, idempotency_key)`, PostgreSQL allows only one `INSERT` to succeed.
   - The losing transaction rolls back and queries `(outlet_id, idempotency_key)`:
     - If `request_payload_hash` matches, it returns the existing `transactionId` and status **without calling Principal**.
     - If `request_payload_hash` differs, it returns `HTTP 409 IDEMPOTENCY_CONFLICT`.
   - If two concurrent requests target the same `(outlet_id, bill_id)` with different idempotency keys, the losing `INSERT` fails on `uq_payments_outlet_bill` and returns `HTTP 409 BILL_ALREADY_RESERVED`.
4. **Stable Transaction References**: The `reference` (`TRX-...`) is generated only for the insert attempt; duplicate requests and retries always reuse the persisted `reference`.
5. **Mock Principal Deduplication**: `mock_principal_payments` enforces `UNIQUE(reference)`. Retries with the same reference and payload return the previously recorded result without incrementing `process_count`.
6. **Atomic Final Status Transitions**: Both `ApplyStatusTransition` and `ProcessCallback` acquire `SELECT ... FROM payments ... FOR UPDATE` inside a database transaction. `SUCCESS` and `FAILED` are terminal: late `PENDING` responses are ignored, duplicate callbacks (`event_id` unique constraint or matching final status) are idempotent no-ops, and conflicting final statuses are logged in `payment_conflicts`.

## 12. Timeout, Retry, HMAC Verification, and Status Rules

- **Timeout & Retry**: `PRINCIPAL_TIMEOUT` (default `2s`) bounds Principal HTTP calls. On timeout, the payment remains `PENDING` in PostgreSQL (`504 Gateway Timeout`). `POST /internal/payments/{transactionId}/retry` re-submits the exact original `reference`, `billId`, and `amount` without creating a new transaction.
- **HMAC-SHA256 Callback Verification**: `POST /callbacks/principal` reads raw HTTP body bytes before any JSON decoding/re-serialization and verifies `X-Signature` using `hmac.Equal`.
- **Status Machine**: Only `PENDING -> SUCCESS` and `PENDING -> FAILED` are permitted. Every transition writes an audit row in `payment_status_history`.

## 13. Automated Tests

Run all unit, integration, and HTTP concurrency tests against PostgreSQL:

```bash
make test-race
```

Expected: All tests in `internal/pkg/security`, `tests/concurrency`, and `tests/integration` pass (`Test1` through `Test7` plus `TestHMACSHA256SignAndVerify`) with zero race conditions.

## 14. Troubleshooting

- **`DATABASE_URL is required`**: Ensure `.env` exists (`cp .env.example .env`) or export `DATABASE_URL`.
- **Port 5432 conflict with Docker**: `docker-compose.yml` maps container PostgreSQL to host port `5433` while services inside Docker communicate over `postgres:5432`.
- **Migration errors**: Ensure PostgreSQL is running and `make migrate-up` has been executed before running local tests.
