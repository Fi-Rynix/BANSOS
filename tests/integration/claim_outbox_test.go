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

func TestClaimRejectAndCancelPublishNoEvent(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 3)
	pengelola := token(pengelolaID, model.RolePengelola)

	rejected := c.claim(peserta(1), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", rejected.ID), pengelola, map[string]string{"status": model.ClaimRejected}, http.StatusOK, "", nil)

	cancelled := c.claim(peserta(2), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", cancelled.ID), peserta(2), nil, http.StatusOK, "", nil)

	for _, id := range []int{rejected.ID, cancelled.ID} {
		if n := psql(t, fmt.Sprintf("SELECT count(*) FROM outbox WHERE (payload->>'claim_id')::int = %d", id)); n != "0" {
			t.Fatalf("klaim %d yang ditolak atau dibatalkan tidak boleh menerbitkan event, dapat %s baris", id, n)
		}
	}
}
