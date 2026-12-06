//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"bansos-backend/app/model"
)

func waitOutboxNotification(t *testing.T, outboxID string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		subject := psql(t, fmt.Sprintf(
			"SELECT subject FROM notifications WHERE outbox_id = %s AND sent_at IS NOT NULL",
			outboxID,
		))
		if subject != "" {
			return subject
		}
		if time.Now().After(deadline) {
			published := psql(t, fmt.Sprintf("SELECT published_at IS NOT NULL FROM outbox WHERE id = %s", outboxID))
			t.Fatalf("worker belum mengirim notifikasi untuk outbox %s dalam 20 detik (published=%s)", outboxID, published)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func TestWorkerProcessesClaimRejectedWaitlistedAndPromotedEvents(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 1)
	pengelola := token(pengelolaID, model.RolePengelola)

	rejected := c.claim(peserta(25), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", rejected.ID), pengelola,
		map[string]string{"status": model.ClaimRejected, "note": "berkas belum lengkap"}, http.StatusOK, "", nil)

	rejectOutboxID := psql(t, fmt.Sprintf(
		"SELECT id FROM outbox WHERE event_type = '%s' AND (payload->>'claim_id')::int = %d",
		model.EventClaimRejected, rejected.ID,
	))
	if rejectOutboxID == "" {
		t.Fatalf("event %s untuk klaim %d tidak ditemukan", model.EventClaimRejected, rejected.ID)
	}
	if got := waitOutboxNotification(t, rejectOutboxID); got != "Klaim BANSOS Ditolak" {
		t.Fatalf("subject notifikasi rejected = %q, want %q", got, "Klaim BANSOS Ditolak")
	}

	holder := c.claim(peserta(26), f.batchID, http.StatusCreated, "")
	waiting := c.claim(peserta(27), f.batchID, http.StatusCreated, "")
	if holder.Status != model.ClaimPending || waiting.Status != model.ClaimWaitlisted {
		t.Fatalf("status awal harus pending dan waitlisted, dapat %s dan %s", holder.Status, waiting.Status)
	}

	waitlistOutboxID := psql(t, fmt.Sprintf(
		"SELECT id FROM outbox WHERE event_type = '%s' AND (payload->>'claim_id')::int = %d",
		model.EventClaimWaitlisted, waiting.ID,
	))
	if waitlistOutboxID == "" {
		t.Fatalf("event %s untuk klaim %d tidak ditemukan", model.EventClaimWaitlisted, waiting.ID)
	}
	if got := waitOutboxNotification(t, waitlistOutboxID); got != "Anda Masuk Daftar Tunggu" {
		t.Fatalf("subject notifikasi waitlisted = %q, want %q", got, "Anda Masuk Daftar Tunggu")
	}

	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", holder.ID), peserta(26), nil, http.StatusOK, "", nil)

	promotedOutboxID := psql(t, fmt.Sprintf(
		"SELECT id FROM outbox WHERE event_type = '%s' AND (payload->>'claim_id')::int = %d",
		model.EventClaimPromoted, waiting.ID,
	))
	if promotedOutboxID == "" {
		t.Fatalf("event %s untuk klaim %d tidak ditemukan", model.EventClaimPromoted, waiting.ID)
	}
	if got := waitOutboxNotification(t, promotedOutboxID); got != "Anda Mendapat Slot" {
		t.Fatalf("subject notifikasi promoted = %q, want %q", got, "Anda Mendapat Slot")
	}
}

func TestExpiryWorkerClosesExpiredBatchAndReleasesSlots(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 3)

	approvedClaim := c.claim(peserta(30), f.batchID, http.StatusCreated, "")
	c.approve(approvedClaim.ID)

	pendingClaim1 := c.claim(peserta(31), f.batchID, http.StatusCreated, "")
	pendingClaim2 := c.claim(peserta(32), f.batchID, http.StatusCreated, "")
	waitlistedClaim := c.claim(peserta(33), f.batchID, http.StatusCreated, "")

	if pendingClaim1.Status != model.ClaimPending || pendingClaim2.Status != model.ClaimPending || waitlistedClaim.Status != model.ClaimWaitlisted {
		t.Fatalf("status awal tidak sesuai: %s, %s, %s", pendingClaim1.Status, pendingClaim2.Status, waitlistedClaim.Status)
	}

	psql(t, fmt.Sprintf("UPDATE batches SET opens_at = NOW() - INTERVAL '10 minutes', closes_at = NOW() - INTERVAL '1 minute' WHERE id = %d", f.batchID))

	deadline := time.Now().Add(75 * time.Second)
	for {
		state := psql(t, fmt.Sprintf("SELECT status || '|' || allocated FROM batches WHERE id = %d", f.batchID))
		if state == "closed|1" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduler belum menutup batch %d dalam 75 detik (state=%s)", f.batchID, state)
		}
		time.Sleep(time.Second)
	}

	rows := psql(t, fmt.Sprintf(
		"SELECT id || ':' || status FROM claims WHERE id IN (%d, %d, %d, %d) ORDER BY id",
		approvedClaim.ID, pendingClaim1.ID, pendingClaim2.ID, waitlistedClaim.ID,
	))
	want := strings.Join([]string{
		fmt.Sprintf("%d:%s", approvedClaim.ID, model.ClaimApproved),
		fmt.Sprintf("%d:%s", pendingClaim1.ID, model.ClaimExpired),
		fmt.Sprintf("%d:%s", pendingClaim2.ID, model.ClaimExpired),
		fmt.Sprintf("%d:%s", waitlistedClaim.ID, model.ClaimExpired),
	}, "\n")
	if rows != want {
		t.Fatalf("status klaim setelah batch kedaluwarsa =\n%s\nwant:\n%s", rows, want)
	}
}