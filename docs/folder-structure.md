# Definisi dan Kegunaan Folder Proyek

Dokumen ini merangkum fungsi setiap folder pada repositori `principal-payment-adapter`.

## 1. `cmd/`
Berisi *entrypoint* (`main.go`) untuk masing-masing aplikasi/binary yang bisa dijalankan:
- **`cmd/api/`**: Menjalankan HTTP server utama **Payment Adapter** (`:8080`).
- **`cmd/mock-principal/`**: Menjalankan HTTP server **Mock Principal** (`:8081`) sebagai simulasi penyedia pembayaran eksternal.
- **`cmd/migrate/`**: CLI untuk menjalankan migrasi skema database (`up`/`down`) dan seed data.

## 2. `internal/`
Berisi kode inti **Payment Adapter** yang bersifat privat (tidak boleh di-import oleh proyek eksternal):
- **`internal/config/`**: Memuat dan memvalidasi konfigurasi dari environment variable (`.env`).
- **`internal/domain/`**: Definisi entitas bisnis (`Outlet`, `Bill`, `Payment`, dll.), konstanta status, dan *typed domain errors*.
- **`internal/handler/`**: Layer HTTP (Chi router, parsing request, validasi dasar, mapping error ke status code, dan response JSON).
- **`internal/middleware/`**: Middleware HTTP untuk autentikasi `Bearer` token outlet dan *structured request logging*.
- **`internal/services/`**: Layer logika bisnis inti (orkestrasi pembayaran, retry, dan pemrosesan callback).
- **`internal/repositories/`**: Kontrak/interface akses data agar layer `services` terpisah dari detail teknis database/HTTP.
  - **`internal/repositories/pg/`**: Implementasi repository PostgreSQL (`pgxpool`), transaksi atomik, penanganan *unique constraint*, dan *row locking* (`FOR UPDATE`).
  - **`internal/repositories/http/`**: Implementasi HTTP client untuk berkomunikasi dengan Mock Principal dengan batas timeout.
- **`internal/pkg/`**: Kumpulan utilitas pendukung internal yang dipakai lintas layer.
  - **`internal/pkg/idempotency/`**: Helper SHA-256 untuk hashing payload request pembayaran dan callback.
  - **`internal/pkg/logger/`**: Konfigurasi logger JSON terstruktur (`log/slog`).
  - **`internal/pkg/security/`**: Helper pembuatan dan verifikasi signature `HMAC-SHA256` (*constant-time*).

## 3. `mock/`
Berisi implementasi **Mock Principal** (terpisah dari logic Adapter utama):
- **`mock/handler/`**: Router dan handler HTTP untuk `/principal/payments` serta endpoint admin dev-only (`/mock/admin/*`).
- **`mock/service/`**: Logika simulasi skenario (normal, sukses/gagal langsung, delay, timeout setelah tercatat) dan pengirim callback bertanda tangan HMAC.
- **`mock/repository/`**: Persistensi data Mock Principal di PostgreSQL (`mock_principal_payments`) untuk menjaga deduplikasi `reference` dan `process_count`.

## 4. `migrations/`
Berisi file SQL migrasi `golang-migrate` (`*.up.sql` dan `*.down.sql`) untuk membuat dan menghapus tabel `outlets`, `bills`, `payments`, `payment_status_history`, `callback_events`, `payment_conflicts`, dan `mock_principal_payments`.

## 5. `tests/`
Berisi pengujian otomatis end-to-end terhadap PostgreSQL dan HTTP server:
- **`tests/fixtures/`**: Menyiapkan data terisolasi per test (outlet, 2 bill Rp60.000, dan `httptest.Server`) serta membersihkannya setelah test selesai.
- **`tests/integration/`**: Pengujian skenario timeout/retry, callback tidak valid/konflik, dan validasi token/nominal.
- **`tests/concurrency/`**: Pengujian request HTTP paralel (duplikat idempotency key, rebutan satu bill, callback bersamaan, dan callback sebelum HTTP response).

## 6. `scripts/`
Berisi skrip bantu untuk pengembangan lokal (`migrate.sh`, `test.sh`, dan `seed.sql` untuk data awal `OUTLET-001`, `BILL-001`, `BILL-002`).

## 7. `docs/`
Berisi dokumentasi teknis proyek: arsitektur & diagram alur (`architecture.md`), kontrak API (`api.md`), Postman collection (`postman_collection.json`), dan panduan struktur folder ini.
