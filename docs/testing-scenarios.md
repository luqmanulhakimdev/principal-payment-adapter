# Panduan Urutan Pemanggilan API (Normal & Negative Case)

Dokumen ini menjelaskan langkah-langkah pemanggilan API untuk menguji **Normal Case** dan **Negative Case** secara manual menggunakan Postman ([postman_collection.json](postman_collection.json)) atau `curl`.

---

## Prasyarat

1. Pastikan PostgreSQL, migrasi, seed data, **Payment Adapter** (`:8080`), dan **Mock Principal** (`:8081`) sudah berjalan (`docker compose up --build` atau `make run`).
2. Data seed default:
   - **Token Outlet**: `test-token-001` (`OUTLET-001`)
   - **Bill tersedia**: `BILL-001` (`60000`, `UNPAID`) dan `BILL-002` (`60000`, `UNPAID`)
   - **Callback Secret**: `development-secret-change-me`

> **Catatan**: Jika `BILL-001` atau `BILL-002` sudah berstatus `PAID` atau sudah punya transaksi, reset DB atau buat bill baru sebelum mengulang skenario dari awal.

---

## A. NORMAL CASE

### 1. Pembayaran Normal Sampai Sukses via Callback
**Tujuan**: Request pembayaran diterima (`PENDING`), lalu diselesaikan oleh callback bertanda tangan HMAC-SHA256 dari Principal.

1. **Pastikan skenario Mock Principal `NORMAL`**:
   - `POST http://localhost:8081/mock/admin/scenario`
   - Body: `{"mode": "NORMAL"}`
   - Hasil: `200 OK`
2. **Kirim pembayaran dari Channel**:
   - `POST http://localhost:8080/payments`
   - Header: `Authorization: Bearer test-token-001`, `Idempotency-Key: pay-normal-1`
   - Body: `{"billId": "BILL-001", "amount": 60000}`
   - Hasil: `202 Accepted` → `{"transactionId": "TRX-...", "status": "PENDING"}`
3. **Kirim Callback `SUCCESS` lewat Mock Principal**:
   - `POST http://localhost:8081/mock/admin/callbacks/send`
   - Body: `{"eventId": "EVT-NORMAL-1", "reference": "<transactionId>", "status": "SUCCESS", "amount": 60000, "count": 1}`
   - Hasil: `200 OK` (`adapterStatusCode: 200`, `paymentStatus: "SUCCESS"`).

---

### 2. Pembayaran `PENDING` Diselesaikan Lewat Retry
**Tujuan**: Principal awalnya mengembalikan `PENDING`, lalu di sisi Principal transaksi selesai dan Adapter mengambil hasil finalnya via Retry.

1. **Kirim pembayaran**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: pay-retry-1`, `BILL-002`, `60000`)
   - Hasil: `202 Accepted` (`status: "PENDING"`), catat `transactionId`.
2. **Ubah status di Mock Principal menjadi `SUCCESS`**:
   - `POST http://localhost:8081/mock/admin/payments/<transactionId>/resolve`
   - Body: `{"status": "SUCCESS"}`
   - Hasil: `200 OK`
3. **Panggil endpoint Retry di Adapter**:
   - `POST http://localhost:8080/internal/payments/<transactionId>/retry`
   - Hasil: `200 OK` → `{"transactionId": "<transactionId>", "status": "SUCCESS"}`.

---

### 3. Request Duplikat Idempotent (Key & Payload Sama)
**Tujuan**: Memastikan pemanggilan ulang dengan `Idempotency-Key` dan payload yang sama tidak membuat transaksi baru.

1. **Kirim request pertama**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: pay-dup-1`, `BILL-001`, `60000`)
   - Hasil: `202 Accepted` (catat `transactionId`).
2. **Kirim request kedua persis sama**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: pay-dup-1`, `BILL-001`, `60000`)
   - Hasil: `202 Accepted` dengan `transactionId` **yang sama persis**, dan Mock Principal hanya memproses 1 kali (`processCount: 1` di `GET /mock/admin/payments`).

---

### 4. Callback Duplikat (`eventId` Sama)
**Tujuan**: Memastikan callback valid yang terkirim ulang tetap mendapat `200 OK` tanpa menduplikasi transisi status.

1. Setelah transaksi selesai (seperti Normal Case #1), kirim ulang callback dengan `eventId` yang sama:
   - `POST http://localhost:8081/mock/admin/callbacks/send`
   - Body: `{"eventId": "EVT-NORMAL-1", "reference": "<transactionId>", "status": "SUCCESS", "amount": 60000, "count": 2}`
   - Hasil: `200 OK` (`duplicate: true`).

---

## B. NEGATIVE CASE

### 1. Autentikasi Token Salah / Tidak Ada
1. Panggil `POST http://localhost:8080/payments` dengan header `Authorization: Bearer token-salah`.
2. Hasil: `401 Unauthorized` (`UNAUTHORIZED`). Tidak ada transaksi dibuat dan tidak ada request ke Principal.

---

### 2. Payload / Nominal / `Idempotency-Key` Tidak Valid
1. **Tanpa `Idempotency-Key`**:
   - `POST http://localhost:8080/payments` tanpa header `Idempotency-Key` → `400 Bad Request` (`MISSING_IDEMPOTENCY_KEY`).
2. **Nominal `0` atau negatif (`-1000`) atau tidak sesuai tagihan (`50000`)**:
   - `POST http://localhost:8080/payments` dengan `Idempotency-Key: pay-invalid-amt` → `400 Bad Request` (`INVALID_AMOUNT`).
3. **Bill tidak ditemukan**:
   - `POST http://localhost:8080/payments` dengan `billId: "BILL-999"` → `404 Not Found` (`BILL_NOT_FOUND`).

---

### 3. Idempotency Conflict (Key Sama, Payload Berbeda)
1. **Kirim transaksi pertama**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: key-conflict-1`, `BILL-001`, `60000`) → `202 Accepted`.
2. **Pakai `Idempotency-Key` yang sama untuk tagihan berbeda**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: key-conflict-1`, `BILL-002`, `60000`)
   - Hasil: `409 Conflict` (`IDEMPOTENCY_CONFLICT`).

---

### 4. Tagihan Sama dengan `Idempotency-Key` Berbeda
1. **Kirim transaksi pertama untuk `BILL-001`**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: key-bill-a`, `BILL-001`, `60000`) → `202 Accepted`.
2. **Kirim transaksi kedua untuk `BILL-001` dengan key berbeda**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: key-bill-b`, `BILL-001`, `60000`)
   - Hasil: `409 Conflict` (`BILL_ALREADY_RESERVED`).

---

### 5. Principal Timeout Setelah Mencatat Pembayaran, Lalu Retry
**Tujuan**: Memastikan Adapter tetap menjaga status `PENDING` saat timeout dan berhasil rekonsiliasi saat retry tanpa memproses ulang di Principal.

1. **Aktifkan simulasi timeout di Mock Principal** (lebih lama dari `PRINCIPAL_TIMEOUT=2s`):
   - `POST http://localhost:8081/mock/admin/scenario`
   - Body: `{"mode": "TIMEOUT_AFTER_RECORD", "delayMs": 3000, "afterTimeoutStatus": "SUCCESS"}`
2. **Kirim pembayaran**:
   - `POST http://localhost:8080/payments` (`Idempotency-Key: pay-timeout-1`, `BILL-001`, `60000`)
   - Hasil: `504 Gateway Timeout` (`PRINCIPAL_TIMEOUT`), namun respons menyertakan `transactionId` dan status di DB tetap `PENDING`.
3. **Panggil Retry**:
   - `POST http://localhost:8080/internal/payments/<transactionId>/retry`
   - Hasil: `200 OK` (`status: "SUCCESS"`). Cek `GET http://localhost:8081/mock/admin/payments` → `processCount` tetap `1`.

---

### 6. Callback Tidak Valid (Signature Salah, Reference Tidak Ada, Nominal Beda)
Panggil langsung `POST http://localhost:8080/callbacks/principal`:

1. **Signature salah**:
   - Header `X-Signature: deadbeef`, body valid → `401 Unauthorized` (`INVALID_SIGNATURE`).
2. **Reference tidak dikenal**:
   - Header `X-Signature` valid (dihitung otomatis jika pakai Postman collection), `reference: "TRX-TIDAK-ADA"` → `404 Not Found` (`PAYMENT_NOT_FOUND`).
3. **Nominal tidak cocok**:
   - Header `X-Signature` valid, `reference` valid, `amount: 99999` → `422 Unprocessable Entity` (`AMOUNT_MISMATCH`).

---

### 7. Callback Konflik Setelah Status Final
**Tujuan**: Memastikan status final (`SUCCESS`) tidak tertimpa oleh callback final yang bertentangan (`FAILED`).

1. Pastikan transaksi `<transactionId>` sudah berstatus `SUCCESS` (dari Normal Case #1 atau #2).
2. Kirim callback `FAILED` dengan `eventId` baru:
   - `POST http://localhost:8081/mock/admin/callbacks/send`
   - Body: `{"eventId": "EVT-CONFLICT-1", "reference": "<transactionId>", "status": "FAILED", "amount": 60000, "count": 1}`
3. Hasil:
   - Endpoint mengembalikan `200 OK` dengan `paymentStatus: "SUCCESS"` (status lama tetap dipertahankan).
   - Konflik tercatat di tabel `payment_conflicts` untuk investigasi.
