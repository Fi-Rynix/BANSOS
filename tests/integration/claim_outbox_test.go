//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"bansos-backend/app/model"
)

// psql menjalankan query lewat docker exec karena port PostgreSQL tidak dibuka ke host.
// Container bawaan bansos-postgres-1, bisa diganti lewat BANSOS_PG_CONTAINER.
func psql(t *testing.T, query string) string {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker tidak tersedia, pemeriksaan outbox dilewati")
	}
	container := os.Getenv("BANSOS_PG_CONTAINER")
	if container == "" {
		container = "bansos-postgres-1"
	}
	out, err := exec.Command("docker", "exec", container, "psql", "-U", "postgres", "-d", "bansos_backend", "-tAc", query).CombinedOutput()
	if err != nil {
		t.Fatalf("psql di container %s: %v: %s", container, err, out)
	}
	return strings.TrimSpace(string(out))
}

func outboxCount(t *testing.T, claimID int) string {
	return psql(t, fmt.Sprintf("SELECT count(*) FROM outbox WHERE event_type = 'claim.approved' AND (payload->>'claim_id')::int = %d", claimID))
}

func TestClaimApprovedPublishesOutboxEvent(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	pengelola := token(pengelolaID, model.RolePengelola)
	pes := peserta(10)

	cl := c.claim(pes, f.batchID, http.StatusCreated, "")
	if n := outboxCount(t, cl.ID); n != "0" {
		t.Fatalf("klaim pending tidak boleh menerbitkan event, dapat %s baris", n)
	}

	c.approve(cl.ID)
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", cl.ID), pengelola, map[string]string{"status": model.ClaimApproved}, http.StatusConflict, "CONFLICT", nil)

	if n := outboxCount(t, cl.ID); n != "1" {
		t.Fatalf("approve harus menerbitkan tepat satu event, dapat %s baris", n)
	}
	row := psql(t, fmt.Sprintf("SELECT id, payload->>'user_id', payload->>'status', payload->>'module_name' FROM outbox WHERE event_type = 'claim.approved' AND (payload->>'claim_id')::int = %d", cl.ID))
	parts := strings.Split(row, "|")
	if len(parts) != 4 || parts[1] != fmt.Sprint(pesertaBase+10) || parts[2] != model.ClaimApproved || parts[3] != "Modul Uji Integrasi War" {
		t.Fatalf("payload event tidak sesuai: %s", row)
	}
	outboxID := parts[0]

	deadline := time.Now().Add(20 * time.Second)
	for {
		sent := psql(t, fmt.Sprintf("SELECT count(*) FROM notifications WHERE outbox_id = %s AND sent_at IS NOT NULL", outboxID))
		if sent == "1" {
			break
		}
		if time.Now().After(deadline) {
			published := psql(t, fmt.Sprintf("SELECT published_at IS NOT NULL FROM outbox WHERE id = %s", outboxID))
			t.Fatalf("worker belum mengirim notifikasi untuk outbox %s dalam 20 detik (published %s)", outboxID, published)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// claimEvents mengembalikan event_type outbox milik satu klaim, urut terbit.
func claimEvents(t *testing.T, claimID int) []string {
	t.Helper()
	out := psql(t, fmt.Sprintf("SELECT event_type FROM outbox WHERE (payload->>'claim_id')::int = %d ORDER BY id", claimID))
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func expectEvents(t *testing.T, claimID int, want ...string) {
	t.Helper()
	got := claimEvents(t, claimID)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("event klaim %d = %v, want %v", claimID, got, want)
	}
}

func eventField(t *testing.T, eventType string, claimID int, field string) string {
	t.Helper()
	return psql(t, fmt.Sprintf("SELECT coalesce(payload->>'%s', '<kosong>') FROM outbox WHERE event_type = '%s' AND (payload->>'claim_id')::int = %d", field, eventType, claimID))
}

func TestClaimRejectPublishesEventWithNote(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 3)
	pengelola := token(pengelolaID, model.RolePengelola)

	rejected := c.claim(peserta(1), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", rejected.ID), pengelola,
		map[string]string{"status": model.ClaimRejected, "note": "berkas tidak lengkap"}, http.StatusOK, "", nil)
	expectEvents(t, rejected.ID, model.EventClaimRejected)
	if note := eventField(t, model.EventClaimRejected, rejected.ID, "note"); note != "berkas tidak lengkap" {
		t.Fatalf("alasan penolakan harus ada di payload, dapat %q", note)
	}
	if status := eventField(t, model.EventClaimRejected, rejected.ID, "status"); status != model.ClaimRejected {
		t.Fatalf("status payload harus rejected, dapat %q", status)
	}

	approved := c.claim(peserta(3), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", approved.ID), pengelola,
		map[string]string{"status": model.ClaimApproved, "note": "catatan internal"}, http.StatusOK, "", nil)
	if note := eventField(t, model.EventClaimApproved, approved.ID, "note"); note != "<kosong>" {
		t.Fatalf("catatan approve tidak boleh ikut payload, dapat %q", note)
	}
}

func TestClaimCancelPublishesNoEvent(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 3)

	cancelled := c.claim(peserta(2), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", cancelled.ID), peserta(2), nil, http.StatusOK, "", nil)
	expectEvents(t, cancelled.ID)
}

func TestClaimWaitlistAndPromotionEvents(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 1)
	pengelola := token(pengelolaID, model.RolePengelola)

	first := c.claim(peserta(14), f.batchID, http.StatusCreated, "")
	second := c.claim(peserta(15), f.batchID, http.StatusCreated, "")
	third := c.claim(peserta(16), f.batchID, http.StatusCreated, "")
	if first.Status != model.ClaimPending || second.Status != model.ClaimWaitlisted || third.Status != model.ClaimWaitlisted {
		t.Fatalf("kuota 1: status harus pending, waitlisted, waitlisted; dapat %s, %s, %s", first.Status, second.Status, third.Status)
	}
	expectEvents(t, first.ID)
	expectEvents(t, second.ID, model.EventClaimWaitlisted)
	expectEvents(t, third.ID, model.EventClaimWaitlisted)
	if uid := eventField(t, model.EventClaimWaitlisted, second.ID, "user_id"); uid != fmt.Sprint(pesertaBase+15) {
		t.Fatalf("user_id payload waitlisted salah: %s", uid)
	}

	// Pembatalan melepas slot: antrean terdepan naik ke pending.
	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", first.ID), peserta(14), nil, http.StatusOK, "", nil)
	expectEvents(t, first.ID)
	expectEvents(t, second.ID, model.EventClaimWaitlisted, model.EventClaimPromoted)
	expectEvents(t, third.ID, model.EventClaimWaitlisted)
	if status := eventField(t, model.EventClaimPromoted, second.ID, "status"); status != model.ClaimPending {
		t.Fatalf("status payload promoted harus pending, dapat %q", status)
	}

	// Pengelola memindah klaim pending ke daftar tunggu: klaim itu dapat
	// waitlisted, slotnya dipakai antrean berikutnya.
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", second.ID), pengelola,
		map[string]string{"status": model.ClaimWaitlisted}, http.StatusOK, "", nil)
	expectEvents(t, second.ID, model.EventClaimWaitlisted, model.EventClaimPromoted, model.EventClaimWaitlisted)
	expectEvents(t, third.ID, model.EventClaimWaitlisted, model.EventClaimPromoted)
}
