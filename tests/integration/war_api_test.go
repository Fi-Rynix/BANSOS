//go:build integration

// Test integrasi war slot dan klaim terhadap API yang sedang berjalan.
//
//	docker compose up -d --build
//	docker compose exec -T postgres psql -U postgres -d bansos_backend < tests/loadtest/seed_users.sql
//	go test -tags integration -v -count=1 ./tests/integration/
//
// API harus berjalan dengan ALLOW_STUB_TOKEN=true. Variabel opsional:
// BANSOS_API_URL (bawaan http://localhost:8081/api/v1).
package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"bansos-backend/app/model"
	"bansos-backend/middleware"
)

// Peserta 900401 sampai 900405 dari seed_users.sql, terpisah dari rentang uji beban.
const (
	pengelolaID = 900000
	pesertaBase = 900400
)

type envelope struct {
	Success bool              `json:"success"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Data    json.RawMessage   `json:"data"`
	Fields  map[string]string `json:"fields"`
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func newClient(t *testing.T) *client {
	base := os.Getenv("BANSOS_API_URL")
	if base == "" {
		base = "http://localhost:8081/api/v1"
	}
	return &client{t: t, base: base, http: &http.Client{Timeout: 10 * time.Second}}
}

func token(id int, role string) string {
	return middleware.StubToken(model.AuthUser{UserID: id, Name: "uji integrasi", Email: "integrasi@bansos.test", Role: role})
}

func peserta(n int) string {
	return token(pesertaBase+n, model.RolePeserta)
}

func (c *client) do(method, path, tok string, body any) (int, envelope) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			c.t.Fatalf("encode body %s %s: %v", method, path, err)
		}
	}
	req, err := http.NewRequest(method, c.base+path, &buf)
	if err != nil {
		c.t.Fatalf("request %s %s: %v", method, path, err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	var env envelope
	if resp.StatusCode != http.StatusNoContent {
		_ = json.NewDecoder(resp.Body).Decode(&env)
	}
	return resp.StatusCode, env
}

// expect memeriksa status HTTP dan kode error, lalu mengisi out dari data bila diberikan.
func (c *client) expect(method, path, tok string, body any, wantStatus int, wantCode string, out any) envelope {
	c.t.Helper()
	status, env := c.do(method, path, tok, body)
	if status != wantStatus {
		c.t.Fatalf("%s %s: status %d (%s %s), want %d", method, path, status, env.Code, env.Message, wantStatus)
	}
	if wantCode != "" && env.Code != wantCode {
		c.t.Fatalf("%s %s: code %s, want %s", method, path, env.Code, wantCode)
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			c.t.Fatalf("decode %s %s: %v", method, path, err)
		}
	}
	return env
}

type fixture struct {
	moduleID int
	batchID  int
	admin    string
}

// setupWar membuat modul baru dengan satu batch berkuota quota yang langsung dibuka.
// Modul baru per run menjaga aturan satu klaim approved per modul tidak bentrok antar run.
func setupWar(c *client, quota int) fixture {
	c.t.Helper()
	admin := token(1, model.RoleAdmin)

	var m model.Module
	c.expect(http.MethodPost, "/modules", admin, map[string]string{
		"code":     fmt.Sprintf("IT-%d", time.Now().UnixNano()),
		"title":    "Modul Uji Integrasi War",
		"category": "pengujian",
		"level":    "beginner",
	}, http.StatusCreated, "", &m)

	f := fixture{moduleID: m.ID, admin: admin}
	f.batchID = openBatch(c, f, quota)
	return f
}

func openBatch(c *client, f fixture, quota int) int {
	c.t.Helper()
	var b model.Batch
	c.expect(http.MethodPost, fmt.Sprintf("/modules/%d/batches", f.moduleID), f.admin, map[string]any{
		"quota":     quota,
		"opens_at":  time.Now().Add(time.Minute).UTC(),
		"closes_at": time.Now().Add(time.Hour).UTC(),
	}, http.StatusCreated, "", &b)
	for _, status := range []string{model.BatchScheduled, model.BatchOpen} {
		c.expect(http.MethodPatch, fmt.Sprintf("/batches/%d/status", b.ID), f.admin, map[string]string{"status": status}, http.StatusOK, "", nil)
	}
	c.t.Cleanup(func() {
		c.do(http.MethodPatch, fmt.Sprintf("/batches/%d/status", b.ID), f.admin, map[string]string{"status": model.BatchClosed})
	})
	return b.ID
}

func (c *client) claim(tok string, batchID, wantStatus int, wantCode string) model.Claim {
	c.t.Helper()
	var cl model.Claim
	var out any
	if wantStatus == http.StatusCreated {
		out = &cl
	}
	c.expect(http.MethodPost, "/claims", tok, map[string]int{"batch_id": batchID}, wantStatus, wantCode, out)
	return cl
}

func (c *client) claimStatus(id int, tok string) string {
	c.t.Helper()
	var cl model.ClaimDetail
	c.expect(http.MethodGet, fmt.Sprintf("/claims/%d", id), tok, nil, http.StatusOK, "", &cl)
	return cl.Status
}

func (c *client) batch(f fixture, id int) model.Batch {
	c.t.Helper()
	var b model.Batch
	c.expect(http.MethodGet, fmt.Sprintf("/batches/%d", id), f.admin, nil, http.StatusOK, "", &b)
	return b
}

func TestClaimRequestValidation(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 1)

	c.expect(http.MethodPost, "/claims", "", map[string]int{"batch_id": f.batchID}, http.StatusUnauthorized, "UNAUTHORIZED", nil)
	c.expect(http.MethodPost, "/claims", token(pengelolaID, model.RolePengelola), map[string]int{"batch_id": f.batchID}, http.StatusForbidden, "FORBIDDEN", nil)

	env := c.expect(http.MethodPost, "/claims", peserta(1), map[string]int{"batch_id": 0}, http.StatusUnprocessableEntity, "VALIDATION_ERROR", nil)
	if env.Fields["batch_id"] == "" {
		t.Fatalf("fields harus memuat batch_id, dapat %v", env.Fields)
	}
	c.expect(http.MethodPost, "/claims", peserta(1), map[string]int{"batch_id": 999999999}, http.StatusNotFound, "NOT_FOUND", nil)
	c.expect(http.MethodGet, "/me/claims?status=unknown", peserta(1), nil, http.StatusUnprocessableEntity, "VALIDATION_ERROR", nil)
}

func TestWarSlotQuotaAndWaitlist(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)

	first := c.claim(peserta(1), f.batchID, http.StatusCreated, "")
	second := c.claim(peserta(2), f.batchID, http.StatusCreated, "")
	third := c.claim(peserta(3), f.batchID, http.StatusCreated, "")

	if first.Status != model.ClaimPending || second.Status != model.ClaimPending {
		t.Fatalf("dua klaim pertama harus pending, dapat %s dan %s", first.Status, second.Status)
	}
	if third.Status != model.ClaimWaitlisted {
		t.Fatalf("klaim setelah kuota penuh harus waitlisted, dapat %s", third.Status)
	}

	c.claim(peserta(1), f.batchID, http.StatusConflict, "CONFLICT")

	b := c.batch(f, f.batchID)
	if b.Allocated != 2 || b.Remaining != 0 {
		t.Fatalf("allocated %d remaining %d, want 2 dan 0", b.Allocated, b.Remaining)
	}
}

func TestClaimVerificationFlow(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	pengelola := token(pengelolaID, model.RolePengelola)

	first := c.claim(peserta(1), f.batchID, http.StatusCreated, "")
	second := c.claim(peserta(2), f.batchID, http.StatusCreated, "")
	waiting := c.claim(peserta(3), f.batchID, http.StatusCreated, "")

	statusPath := func(id int) string { return fmt.Sprintf("/claims/%d/status", id) }

	c.expect(http.MethodPatch, statusPath(first.ID), peserta(1), map[string]string{"status": model.ClaimApproved}, http.StatusForbidden, "FORBIDDEN", nil)
	c.expect(http.MethodPatch, statusPath(first.ID), pengelola, map[string]string{"status": model.ClaimPending}, http.StatusUnprocessableEntity, "VALIDATION_ERROR", nil)

	var approved model.Claim
	c.expect(http.MethodPatch, statusPath(first.ID), pengelola, map[string]string{"status": model.ClaimApproved, "note": "berkas lengkap"}, http.StatusOK, "", &approved)
	if approved.Status != model.ClaimApproved || approved.DecidedAt == nil {
		t.Fatalf("klaim harus approved dengan decided_at, dapat %s %v", approved.Status, approved.DecidedAt)
	}
	c.expect(http.MethodPatch, statusPath(first.ID), pengelola, map[string]string{"status": model.ClaimApproved}, http.StatusConflict, "CONFLICT", nil)

	var logs []model.ClaimLog
	c.expect(http.MethodGet, fmt.Sprintf("/claims/%d/logs", first.ID), peserta(1), nil, http.StatusOK, "", &logs)
	if len(logs) != 2 {
		t.Fatalf("log klaim harus 2 baris, dapat %d", len(logs))
	}
	got := map[string]bool{}
	for _, l := range logs {
		got[l.ToStatus] = true
	}
	if !got[model.ClaimPending] || !got[model.ClaimApproved] {
		t.Fatalf("log harus memuat pending dan approved, dapat %v", got)
	}

	// Penolakan melepas slot, antrean terdepan naik ke pending.
	c.expect(http.MethodPatch, statusPath(second.ID), pengelola, map[string]string{"status": model.ClaimRejected}, http.StatusOK, "", nil)
	if s := c.claimStatus(waiting.ID, pengelola); s != model.ClaimPending {
		t.Fatalf("klaim daftar tunggu %d harus naik ke pending, dapat %s", waiting.ID, s)
	}
	if b := c.batch(f, f.batchID); b.Allocated != 2 {
		t.Fatalf("setelah promosi allocated %d, want 2", b.Allocated)
	}
	c.expect(http.MethodPatch, statusPath(second.ID), pengelola, map[string]string{"status": model.ClaimApproved}, http.StatusConflict, "CONFLICT", nil)

	// Peserta dengan klaim approved tidak bisa ikut war batch lain di modul yang sama.
	otherBatch := openBatch(c, f, 5)
	c.claim(peserta(1), otherBatch, http.StatusConflict, "CONFLICT")
	c.claim(peserta(2), otherBatch, http.StatusCreated, "")
}

func TestClaimCancelAndOwnership(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 1)

	holder := c.claim(peserta(1), f.batchID, http.StatusCreated, "")
	waiting := c.claim(peserta(2), f.batchID, http.StatusCreated, "")

	c.expect(http.MethodGet, fmt.Sprintf("/claims/%d", holder.ID), peserta(2), nil, http.StatusNotFound, "NOT_FOUND", nil)
	c.expect(http.MethodGet, fmt.Sprintf("/claims/%d/logs", holder.ID), peserta(2), nil, http.StatusNotFound, "NOT_FOUND", nil)
	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", holder.ID), peserta(2), nil, http.StatusNotFound, "NOT_FOUND", nil)

	var cancelled model.Claim
	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", holder.ID), peserta(1), map[string]string{"note": "jadwal bentrok"}, http.StatusOK, "", &cancelled)
	if cancelled.Status != model.ClaimCancelled {
		t.Fatalf("klaim harus cancelled, dapat %s", cancelled.Status)
	}
	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", holder.ID), peserta(1), nil, http.StatusConflict, "CONFLICT", nil)

	if s := c.claimStatus(waiting.ID, peserta(2)); s != model.ClaimPending {
		t.Fatalf("pembatalan harus menaikkan daftar tunggu ke pending, dapat %s", s)
	}

	// Klaim ulang di batch yang sama tetap ditolak walau klaim lama sudah batal.
	c.claim(peserta(1), f.batchID, http.StatusConflict, "CONFLICT")

	var history []model.ClaimDetail
	c.expect(http.MethodGet, "/me/claims?status=cancelled", peserta(1), nil, http.StatusOK, "", &history)
	found := false
	for _, h := range history {
		if h.ID == holder.ID {
			found = true
			if h.ModuleID != f.moduleID || h.ModuleTitle == "" {
				t.Fatalf("riwayat harus memuat modul %d beserta judul, dapat %d %q", f.moduleID, h.ModuleID, h.ModuleTitle)
			}
		}
		if h.Status != model.ClaimCancelled {
			t.Fatalf("filter status cancelled mengembalikan klaim %s", h.Status)
		}
	}
	if !found {
		t.Fatalf("klaim %d tidak muncul di riwayat peserta", holder.ID)
	}
}

func TestClaimOutsideWarWindow(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 3)

	var draft model.Batch
	c.expect(http.MethodPost, fmt.Sprintf("/modules/%d/batches", f.moduleID), f.admin, map[string]any{
		"quota":     3,
		"opens_at":  time.Now().Add(time.Hour).UTC(),
		"closes_at": time.Now().Add(2 * time.Hour).UTC(),
	}, http.StatusCreated, "", &draft)
	c.claim(peserta(1), draft.ID, http.StatusNotFound, "NOT_FOUND")

	c.expect(http.MethodPatch, fmt.Sprintf("/batches/%d/status", draft.ID), f.admin, map[string]string{"status": model.BatchScheduled}, http.StatusOK, "", nil)
	c.claim(peserta(1), draft.ID, http.StatusConflict, "CONFLICT")

	c.expect(http.MethodPatch, fmt.Sprintf("/batches/%d/status", f.batchID), f.admin, map[string]string{"status": model.BatchClosed}, http.StatusOK, "", nil)
	c.claim(peserta(1), f.batchID, http.StatusConflict, "CONFLICT")
}
