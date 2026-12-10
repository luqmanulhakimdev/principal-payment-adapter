# Architecture — Principal Payment Adapter

## Overview

The **Principal Payment Adapter** is designed as a **Modular Monolith** in Go, separating HTTP transport, domain/application logic, PostgreSQL persistence, and external Principal HTTP integration into focused packages:

- `internal/handler` & `internal/middleware`: HTTP routing (Chi), Bearer token authentication, request validation, and consistent JSON error/response mapping.
- `internal/services`: Business rules, payment orchestration, retry orchestration, and callback validation.
- `internal/repositories/pg`: PostgreSQL persistence (`pgxpool`), atomic transactions, unique constraint conflict resolution, and `SELECT ... FOR UPDATE` row locking.
- `internal/repositories/http`: HTTP client for Mock Principal with strict request timeouts.
- `internal/pkg/security` & `internal/pkg/idempotency`: Constant-time HMAC-SHA256 signature verification on raw request bytes and deterministic SHA-256 payload hashing.

The **Mock Principal** (`cmd/mock-principal` + `mock/`) runs as a separate HTTP service backed by PostgreSQL (`mock_principal_payments`) to simulate an external payment provider with reference-level deduplication, configurable delays/timeouts, and signed callback delivery.

---

## Concurrency & Transaction Boundaries

1. **Idempotent Payment Creation (`CreateOrGetIdempotent`)**:
   - Runs inside a PostgreSQL transaction.
   - Inserts into `payments` with `UNIQUE (outlet_id, idempotency_key)` and `UNIQUE (outlet_id, bill_id)` constraints, and records the initial `PENDING` row in `payment_status_history`.
   - On a `23505` unique violation, the transaction rolls back and queries `(outlet_id, idempotency_key)`:
     - Matching `request_payload_hash` → returns the existing payment without calling Principal.
     - Mismatched `request_payload_hash` → returns `409 IDEMPOTENCY_CONFLICT`.
     - Missing `(outlet_id, idempotency_key)` → the violation was on `(outlet_id, bill_id)` from a different key → returns `409 BILL_ALREADY_RESERVED`.
   - Only the winning request that inserted the `payments` row initiates the HTTP call to Mock Principal.

2. **Atomic Status Transitions (`ApplyStatusTransition` & `ProcessCallback`)**:
   - Acquires a row-level lock (`SELECT ... FROM payments ... FOR UPDATE`).
   - Terminal statuses (`SUCCESS`, `FAILED`) are immutable:
     - Late `PENDING` HTTP responses are ignored.
     - Matching final statuses are treated as idempotent.
     - Conflicting final statuses (`SUCCESS` vs `FAILED`) are recorded in `payment_conflicts` while preserving the existing status.
   - Callback deduplication checks `callback_events` (`UNIQUE(event_id)`) inside the same transaction as the `FOR UPDATE` payment lock.

---

## Sequence Diagrams

### A. Normal Payment Flow

```mermaid
sequenceDiagram
    autonumber
    participant Channel
    participant Adapter as Payment Adapter
    participant DB as PostgreSQL
    participant Principal as Mock Principal

    Channel->>Adapter: POST /payments (Bearer token, Idempotency-Key, billId, amount)
    Adapter->>DB: Validate outlet token & bill
    Adapter->>DB: TX: INSERT payments (PENDING) + payment_status_history
    DB-->>Adapter: Committed (created=true)
    Adapter->>Principal: POST /principal/payments (reference, billId, amount)
    Principal->>DB: INSERT mock_principal_payments (UNIQUE reference)
    Principal-->>Adapter: 200 OK (status: PENDING)
    Adapter->>DB: TX: Update principal_response (status remains PENDING)
    Adapter-->>Channel: 202 Accepted (transactionId, status: PENDING)
```

### B. Payment Timeout and Retry Flow

```mermaid
sequenceDiagram
    autonumber
    participant Channel
    participant Adapter as Payment Adapter
    participant DB as PostgreSQL
    participant Principal as Mock Principal

    Channel->>Adapter: POST /payments (Idempotency-Key: k1)
    Adapter->>DB: TX: INSERT payments (TRX-001, PENDING)
    Adapter->>Principal: POST /principal/payments (TRX-001)
    Principal->>DB: INSERT mock_principal_payments (TRX-001, SUCCESS, process_count=1)
    Note over Principal: Simulates delay > Adapter timeout
    Adapter--xPrincipal: HTTP Client Timeout (2s)
    Note over Adapter,DB: Transaction remains PENDING in DB
    Adapter-->>Channel: 504 Gateway Timeout (transactionId: TRX-001, status: PENDING)

    Channel->>Adapter: POST /internal/payments/TRX-001/retry
    Adapter->>DB: Load payment TRX-001 (PENDING)
    Adapter->>Principal: POST /principal/payments (same reference TRX-001)
    Principal->>DB: Lookup TRX-001 (already exists, process_count stays 1)
    Principal-->>Adapter: 200 OK (status: SUCCESS)
    Adapter->>DB: TX: FOR UPDATE -> PENDING to SUCCESS + history + bill PAID
    Adapter-->>Channel: 200 OK (transactionId: TRX-001, status: SUCCESS)
```

### C. Callback Flow

```mermaid
sequenceDiagram
    autonumber
    participant Principal as Mock Principal
    participant Adapter as Payment Adapter
    participant DB as PostgreSQL

    Principal->>Adapter: POST /callbacks/principal (X-Signature, raw JSON body)
    Adapter->>Adapter: Verify HMAC-SHA256 on raw body bytes
    Adapter->>DB: TX: SELECT payment FOR UPDATE + validate amount
    Adapter->>DB: INSERT callback_events (ON CONFLICT event_id DO NOTHING)
    alt New eventId & payment PENDING
        Adapter->>DB: UPDATE payments -> SUCCESS/FAILED + INSERT history + mark bill PAID
    else Duplicate eventId or already matching final status
        Note over Adapter,DB: Idempotent no-op, no extra history row
    else Conflicting final status
        Adapter->>DB: INSERT payment_conflicts (preserve existing status)
    end
    DB-->>Adapter: Commit
    Adapter-->>Principal: 200 OK
```

### D. Concurrent Duplicate Payment Flow

```mermaid
sequenceDiagram
    autonumber
    participant ReqA as Request A (same key)
    participant ReqB as Request B (same key)
    participant Adapter as Payment Adapter
    participant DB as PostgreSQL
    participant Principal as Mock Principal

    par Concurrent HTTP Requests
        ReqA->>Adapter: POST /payments (Idempotency-Key: pay-001)
        ReqB->>Adapter: POST /payments (Idempotency-Key: pay-001)
    end

    Adapter->>DB: ReqA TX: INSERT payments -> succeeds (TRX-001)
    Adapter->>DB: ReqB TX: INSERT payments -> 23505 Unique Violation
    DB-->>Adapter: ReqB rolls back, reads existing TRX-001, compares payload hash
    Adapter-->>ReqB: 202 Accepted (TRX-001, PENDING) [No Principal call]

    Adapter->>Principal: ReqA only: POST /principal/payments (TRX-001)
    Principal-->>Adapter: 200 OK (PENDING)
    Adapter-->>ReqA: 202 Accepted (TRX-001, PENDING)
```
