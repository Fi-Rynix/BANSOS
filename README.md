# BANSOS

Nama sistem: BANSOS (Bagi Akses, Naik Skill, Online Sertifikat)

Tagline: war-nya belajar, hasilnya sertifikat.

## Anggota dan Peran

Pembagian kerja mengikuti arahan dosen: dipotong per role RBAC terlebih dahulu, lalu di dalam role dipotong per modul dan fitur. Setiap anggota memikul satu role utuh dari entity sampai route. Skeleton infrastruktur (init module, config, helper dasar, docker compose) dikerjakan bersama di awal lewat PR kecil. Branch diberi nama pemikul role lalu fiturnya, dan dibiarkan ada setelah PR di-merge sebagai jejak penugasan.

| Anggota | Role yang dipikul | Cakupan | Contoh branch |
|---------|-------------------|---------|---------------|
| Rafi Ihya Azzaky | Admin | Git Master; auth, RBAC, kelola user, kelola modul, kelola batch kuota; penjaga file jahitan; review semua PR | ihya/auth-rbac, ihya/module-crud, ihya/batch-quota |
| Daffa Eka Saputra | Peserta | katalog, war slot, klaim dan log klaim, progres belajar, kuis, riwayat, verifikasi sertifikat publik, uji beban war | daffa/war-claim, daffa/progress-quiz, daffa/certificate-verify |
| Valentino Chandra | Pengelola | verifikasi klaim, validasi kelulusan, penerbitan dan pencabutan sertifikat, konten modul MongoDB, outbox dan worker notifikasi | valen/verification, valen/content-mongo, valen/worker-notify |

Pakta kerja antar anggota (wilayah file, aturan boleh dan tidak boleh, ritus koordinasi) ada di pakta-kerja-tim.md, sedangkan jadwal kerja, peta dependency, penamaan branch, dan reservasi migration ada di roadmap-kerja-tim.md. Keduanya disimpan di repo BANSOS-team-docs.

## Deskripsi

BANSOS adalah sistem distribusi modul pembelajaran IT bersertifikat dengan kuota terbatas. Penyelenggara membuka gelombang penyaluran (batch) berisi slot belajar yang jumlahnya terbatas, lalu peserta berebut slot tersebut dalam waktu terbatas (war). Yang berhasil mendapat slot menyelesaikan modul pembelajaran, dan setelah lulus penilaian menerima sertifikat digital bernomor unik yang dapat diverifikasi secara publik.

Sistem mencegah dua peserta mendapat slot terakhir yang sama secara bersamaan, mencegah satu peserta mengklaim dua slot pada batch yang sama, dan memastikan satu nomor sertifikat hanya pernah diterbitkan satu kali.

## Role pada Sistem

| Role | Hak akses utama |
|------|-----------------|
| Admin | Seluruh permission: kelola user dan role, katalog modul, batch kuota, serta semua hak pengelola |
| Pengelola | Menyetujui, menolak, atau memindahkan klaim ke daftar tunggu; mengelola konten modul; menerbitkan dan mencabut sertifikat |
| Peserta | Melihat katalog, war slot, membatalkan klaim, belajar dan mengerjakan kuis, melihat riwayat dan sertifikat sendiri |

Hak akses diperiksa per permission (contoh `claim:create`, `claim:verify`, `certificate:issue`), bukan per nama role. Daftar lengkapnya ada di `migrations/002_create_rbac.sql`.

## Fitur

| No | Fitur | Role |
|----|-------|------|
| 1 | Registrasi, login (dengan rate limit), refresh token, logout | Semua |
| 2 | Kelola user: daftar, ubah nama, ubah role, aktif atau nonaktifkan akun | Admin |
| 3 | Kelola modul pembelajaran (tambah, lihat, ubah, hapus) dan katalog dengan filter serta cursor pagination | Admin, semua yang login |
| 4 | Kelola batch kuota per modul (buat, ubah, ubah status, hapus) | Admin |
| 5 | War slot: klaim slot batch yang sedang buka; kuota penuh masuk daftar tunggu | Peserta |
| 6 | Setujui, tolak, atau pindahkan klaim ke daftar tunggu; promosi otomatis dari daftar tunggu | Pengelola |
| 7 | Batalkan klaim | Peserta |
| 8 | Riwayat klaim sendiri dan log perubahan status klaim | Peserta, Pengelola |
| 9 | Konten modul (bab, lesson, kuis) di MongoDB | Pengelola mengelola, semua yang login membaca |
| 10 | Belajar: tandai lesson selesai, kerjakan kuis (ambang lulus 75), ringkasan progres | Peserta |
| 11 | Penerbitan dan pencabutan sertifikat setelah semua lesson dan kuis lulus | Pengelola |
| 12 | Daftar sertifikat sendiri | Peserta |
| 13 | Verifikasi sertifikat publik lewat nomor serial | Semua (tanpa login) |
| 14 | Notifikasi hasil klaim dan sertifikat lewat outbox dan worker, expire batch otomatis tiap menit | Background |

## Pemetaan Fitur ke Materi Modul

| Modul | Diterapkan di |
|-------|---------------|
| 2. REST API dan HTTP | Metode dan status code yang tepat di seluruh endpoint, termasuk 409 saat konflik war |
| 3. Database dan Repository | Migrasi PostgreSQL, query berparameter, filter dan paginasi di sisi database |
| 4. Clean Architecture | Layer model, repository, service, route sesuai struktur modul kuliah |
| 5. Authentication | Register, login, hash password, access dan refresh token, rate limit login |
| 6. Authorization dan RBAC | Tabel roles, permissions, role_permissions; ownership di layer service |
| 7. Advanced API Design | Validator deklaratif, cursor pagination katalog dan riwayat, error code stabil plus request id |
| 8. UTS | Integrasi seluruh lapisan menjadi satu alur utuh |
| 9. Transactions dan Concurrency | War slot atomik, unique constraint anti klaim ganda, nomor sertifikat unik, uji beban serentak |
| 10. MongoDB | Konten modul embedded, progres idempoten, index unik dan gabungan |
| 11. Background Jobs | Outbox, Asynq, notifikasi hasil klaim dan sertifikat, expire batch dan release slot |
| 12. Testing, Swagger, Docker | Unit test rules, integration test, uji beban, Swagger UI, docker compose penuh, CI |

## Teknologi

| Bagian | Teknologi |
|--------|-----------|
| Bahasa dan framework | Go 1.26, Fiber v2 |
| Database transaksional | PostgreSQL 16 (pgxpool) |
| Konten dan progres | MongoDB 7 (mongo-driver v2) |
| Antrian dan job terjadwal | Redis 7.4, Asynq |
| Autentikasi | JWT access token, refresh token tersimpan sebagai hash, bcrypt |
| Dokumentasi API | Swagger (swag) di `/swagger/index.html` |
| Container | Docker, docker compose |
| CI | GitHub Actions: build, vet, test |

## Struktur Folder

Mengikuti struktur Clean Architecture yang dipakai modul praktikum sepanjang semester, tanpa istilah controller atau handler.

```
bansos-backend/
├── main.go            titik masuk, flag -role (api, worker, all), graceful shutdown
├── api.go             perakitan dependency dan server HTTP
├── worker.go          relay outbox, worker Asynq, scheduler expire batch
├── app/
│   ├── model/         user, module, batch, claim, content, progress, certificate, notification, DTO
│   ├── repository/    query PostgreSQL, dbtx, tx manager, koleksi MongoDB, outbox
│   └── service/       auth, user, module, batch, claim, content, progress, certificate, worker, fungsi rules murni
├── config/            app (perakitan Fiber dan ErrorHandler), env, logger, queue
├── database/          postgres (pgxpool), mongo
├── helper/            response, request, errors, jwt, security, cursor, validator, mailer
├── middleware/        logger, recover, cors, requireJSON, auth, permission
├── route/             pemasangan endpoint ke service, satu file per domain
├── migrations/        file SQL berurutan 001 sampai 011
├── tests/             service (unit), integration, loadtest
├── docs/              hasil swag init
├── postman/           collection dan environment Postman
├── .github/workflows/ CI
├── Dockerfile
├── docker-compose.yml
├── .env.example
└── README.md
```

Struktur ini sama dengan pola proyek api-students pada semester ini, hanya diisi domain baru: module, batch, claim, content, progress, certificate.

## Menjalankan Proyek

### Dengan Docker (disarankan)

1. Salin `.env.example` menjadi `.env`, lalu isi minimal `DB_PASSWORD` dan `JWT_SECRET`.
2. Jalankan seluruh sistem (API, worker, PostgreSQL, MongoDB, Redis):

```
docker compose up -d --build
docker compose ps
```

3. Migrasi di folder `migrations/` dijalankan otomatis oleh PostgreSQL saat volume database pertama kali dibuat, termasuk seed role, permission, dan akun admin `admin-bansos@gmail.com`.

| Layanan | Alamat dari laptop |
|---------|--------------------|
| API | http://localhost:8081/api/v1 |
| Health check | http://localhost:8081/api/v1/health |
| Swagger UI | http://localhost:8081/swagger/index.html |
| MongoDB | mongodb://localhost:27017 (database `bansos_backend`) |

Port API 8081 dipakai supaya tidak bentrok dengan `go run` di port 3000. Jika di laptop sudah ada MongoDB lain yang memakai port 27017 (misalnya service MongoDB Windows), port Mongo milik Docker tidak bisa terbuka; pindahkan ke port lain lewat `docker-compose.override.yml`.

### Tanpa Docker untuk API

PostgreSQL, MongoDB, dan Redis tetap perlu berjalan. Isi `.env` sesuai alamat masing-masing, lalu:

```
go run . -role=all
```

Flag `-role` menerima `api`, `worker`, atau `all`. API mendengarkan di `APP_PORT` (bawaan 3000).

### Postman

Folder `postman/` berisi collection lengkap (`BANSOS.postman_collection.json`), collection demo (`BANSOS-demo.postman_collection.json`), dan environment lokal. Saat API berjalan lewat Docker, ubah variabel `baseUrl` menjadi `http://localhost:8081/api/v1`.

## Endpoint

Semua endpoint berada di bawah `/api/v1`. Selain `/health`, `/auth/*`, dan `/certificates/verify/:serial`, endpoint memerlukan header `Authorization: Bearer <access_token>`.

| Kelompok | Endpoint |
|----------|----------|
| Umum | `GET /health`, `GET /me` |
| Auth | `POST /auth/register`, `POST /auth/login`, `POST /auth/refresh`, `POST /auth/logout`, `GET /auth/me` |
| User (admin) | `GET /admin/users`, `GET /admin/users/:id`, `PATCH /admin/users/:id/role`, `PATCH /admin/users/:id/name`, `PATCH /admin/users/:id/active` |
| Modul | `GET /modules`, `GET /modules/:id`, `POST /modules`, `PUT /modules/:id`, `DELETE /modules/:id` |
| Konten modul | `GET /modules/:id/content`, `PUT /modules/:id/content` |
| Batch | `GET /modules/:id/batches`, `POST /modules/:id/batches`, `GET /batches/:id`, `PUT /batches/:id`, `PATCH /batches/:id/status`, `DELETE /batches/:id` |
| Klaim | `POST /claims`, `GET /claims/:id`, `GET /claims/:id/logs`, `POST /claims/:id/cancel`, `PATCH /claims/:id/status`, `GET /batches/:id/claims`, `GET /me/claims` |
| Progres dan kuis | `GET /me/progress`, `GET /me/progress/:id`, `POST /me/progress/:id/lessons`, `POST /me/progress/:id/quizzes` |
| Sertifikat | `POST /certificates`, `PATCH /certificates/:id/revoke`, `GET /certificates/mine`, `GET /certificates/verify/:serial` |

Rincian request, response, dan kode error ada di Swagger UI.

## Rancangan Database

### PostgreSQL (data transaksional)

| Tabel | Kolom utama | Relasi |
|-------|-------------|--------|
| users | id, name, email (unik), password (hash bcrypt), role (FK ke roles.name), is_active, created_at, updated_at | Satu user punya satu role, banyak klaim dan sertifikat |
| roles | name (PK), description, created_at | Satu role punya banyak user dan banyak permission |
| permissions | name (PK), description | Dipakai banyak role |
| role_permissions | role_name, permission_name | Penghubung role dan permission, PK gabungan |
| refresh_tokens | id, user_id, token_hash (unik), expires_at, revoked_at, created_at | Milik satu user; token disimpan sebagai hash |
| modules | id, code (unik), title, category, level, description, is_active, created_at | Satu modul punya banyak batch |
| batches | id, module_id, quota, allocated, opens_at, closes_at, status, created_at | Milik satu modul, punya banyak klaim; `allocated` dijaga antara 0 dan `quota` |
| claims | id, user_id, batch_id, status, claimed_at, decided_at, created_at | Milik satu user dan satu batch; unik per (user_id, batch_id) |
| claim_logs | id, claim_id, actor_id, from_status, to_status, note, created_at | Mencatat setiap perubahan status klaim |
| certificates | id, serial (unik), user_id, module_id, claim_id (unik), status, issued_at, revoked_at, created_at | Milik satu user dan satu modul; unik per (user_id, module_id) |
| outbox | id, event_type, payload (JSONB), created_at, published_at | Event ditulis dalam transaksi yang sama dengan perubahan data |
| notifications | id, outbox_id, user_id, channel, subject, body, sent_at | Hasil worker notifikasi; unik per (outbox_id, user_id) supaya tidak terkirim ganda |

### MongoDB (konten dan progres)

| Koleksi | Bentuk dokumen | Keputusan desain |
|---------|----------------|------------------|
| module_contents | module_id, title, chapters (array bab, tiap bab berisi array lesson: slug, title, body), quizzes (array kuis: slug, title, questions), created_at, updated_at | Konten di-embed karena selalu dibaca utuh per modul; index unik `module_id` |
| progress | user_id, module_id, completed_lessons (array slug), quiz_scores (map slug ke skor terbaik), updated_at | Satu dokumen per user per modul dengan index unik (user_id, module_id); update atomik dan idempoten |

Koleksi `module_reviews` sempat dirancang sebagai fitur tambahan, tetapi belum diimplementasikan.

### Alur status

| Entitas | Alur |
|---------|------|
| Batch | draft, scheduled, open, closed |
| Klaim | pending, approved, rejected, cancelled, expired, waitlisted |
| Sertifikat | requested, issued, revoked |

Nomor serial sertifikat berformat `BANSOS-<kode modul>-<tahun>-<8 karakter hex acak>`.

Event outbox: `claim.approved`, `claim.rejected`, `claim.waitlisted`, `claim.promoted`, `certificate.issued`, `certificate.revoked`. Pengiriman email disimulasikan oleh `LogMailer`, yang menulis pesan ke file log.

Titik rebutan (untuk uji konkurensi): dua request war pada slot terakhir batch, dua submit klaim serentak dari user yang sama, dan dua penerbitan sertifikat dengan serial yang sama. Ketiganya harus menghasilkan tepat satu keberhasilan dan sisanya konflik 409.

## ERD

ERD digambar dengan dbdiagram.io. Salin kode berikut ke dbdiagram.io untuk menghasilkan gambar.

```
Table users {
  id serial [pk]
  name varchar
  email varchar [unique]
  password varchar
  role varchar [ref: > roles.name]
  is_active boolean
  created_at timestamptz
  updated_at timestamptz
}

Table roles {
  name varchar [pk]
  description varchar
  created_at timestamptz
}

Table permissions {
  name varchar [pk]
  description varchar
}

Table role_permissions {
  role_name varchar [ref: > roles.name]
  permission_name varchar [ref: > permissions.name]

  indexes {
    (role_name, permission_name) [pk]
  }
}

Table refresh_tokens {
  id bigserial [pk]
  user_id int [ref: > users.id]
  token_hash char(64) [unique]
  expires_at timestamptz
  revoked_at timestamptz
  created_at timestamptz
}

Table modules {
  id serial [pk]
  code varchar [unique]
  title varchar
  category varchar
  level varchar
  description text
  is_active boolean
  created_at timestamptz
}

Table batches {
  id serial [pk]
  module_id int [ref: > modules.id]
  quota int
  allocated int
  opens_at timestamptz
  closes_at timestamptz
  status varchar
  created_at timestamptz
}

Table claims {
  id serial [pk]
  user_id int [ref: > users.id]
  batch_id int [ref: > batches.id]
  status varchar
  claimed_at timestamptz
  decided_at timestamptz
  created_at timestamptz

  indexes {
    (user_id, batch_id) [unique]
  }
}

Table claim_logs {
  id serial [pk]
  claim_id int [ref: > claims.id]
  actor_id int [ref: > users.id]
  from_status varchar
  to_status varchar
  note text
  created_at timestamptz
}

Table certificates {
  id serial [pk]
  serial varchar [unique]
  user_id int [ref: > users.id]
  module_id int [ref: > modules.id]
  claim_id int [unique, ref: - claims.id]
  status varchar
  issued_at timestamptz
  revoked_at timestamptz
  created_at timestamptz

  indexes {
    (user_id, module_id) [unique]
  }
}

Table outbox {
  id bigserial [pk]
  event_type varchar
  payload jsonb
  created_at timestamptz
  published_at timestamptz
}

Table notifications {
  id bigserial [pk]
  outbox_id bigint
  user_id int [ref: > users.id]
  channel varchar
  subject varchar
  body text
  sent_at timestamptz

  indexes {
    (outbox_id, user_id) [unique]
  }
}
```

## Pengujian

| Jenis | Lokasi | Perintah |
|-------|--------|----------|
| Unit test rules dan service | `tests/service/`, `helper/` | `go test ./...` |
| Integration test (war, klaim, outbox, progres, kuis, sertifikat, konten) | `tests/integration/` | `go test -tags integration -v -count=1 ./tests/integration/` |
| Uji beban war slot | `tests/loadtest/` | `go test -tags loadtest -v -count=1 ./tests/loadtest/` |

Integration test dan uji beban berjalan terhadap API yang sudah hidup lewat Docker, dengan `ALLOW_STUB_TOKEN=true` di `.env`. Sebelum menjalankannya, isi user uji:

```
docker compose exec -T postgres psql -U postgres -d bansos_backend < tests/loadtest/seed_users.sql
```

Variabel opsional: `BANSOS_API_URL` (bawaan `http://localhost:8081/api/v1`), serta `WAR_USERS` (bawaan 300), `WAR_QUOTA` (bawaan 10), dan `WAR_MODULE_ID` (bawaan 1) untuk uji beban. CI di GitHub Actions menjalankan `go build`, `go vet`, dan `go test ./...` pada setiap push dan pull request ke `main`.
