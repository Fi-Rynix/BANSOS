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

func assertSingleClaimNotification(t *testing.T, eventType string, claimID int, wantSubject string) {
	t.Helper()

	outboxCount := psql(t, fmt.Sprintf(
		"SELECT count(*) FROM outbox WHERE event_type = '%s' AND (payload->>'claim_id')::int = %d",
		eventType, claimID,
	))
	if outboxCount != "1" {
		t.Fatalf("event %s untuk klaim %d harus tepat 1 di outbox, dapat %s", eventType, claimID, outboxCount)
	}

	outboxID := psql(t, fmt.Sprintf(
		"SELECT id FROM outbox WHERE event_type = '%s' AND (payload->>'claim_id')::int = %d",
		eventType, claimID,
	))

	deadline := time.Now().Add(20 * time.Second)
	for {
		sentCount := psql(t, fmt.Sprintf(
			"SELECT count(*) FROM notifications WHERE outbox_id = %s AND sent_at IS NOT NULL",
			outboxID,
		))
		if sentCount == "1" {
			break
		}
		if sentCount != "0" {
			t.Fatalf("notifikasi terkirim untuk outbox %s (%s) harus tepat 1, dapat %s", outboxID, eventType, sentCount)
		}
		if time.Now().After(deadline) {
			published := psql(t, fmt.Sprintf("SELECT published_at IS NOT NULL FROM outbox WHERE id = %s", outboxID))
			t.Fatalf("worker belum mengirim notifikasi untuk outbox %s dalam 20 detik (published=%s)", outboxID, published)
		}
		time.Sleep(500 * time.Millisecond)
	}

	totalNotifCount := psql(t, fmt.Sprintf(
		"SELECT count(*) FROM notifications WHERE outbox_id = %s",
		outboxID,
	))
	if totalNotifCount != "1" {
		t.Fatalf("total baris notifikasi untuk outbox %s (%s) harus tepat 1, dapat %s", outboxID, eventType, totalNotifCount)
	}

	subject := psql(t, fmt.Sprintf(
		"SELECT subject FROM notifications WHERE outbox_id = %s AND sent_at IS NOT NULL",
		outboxID,
	))
	if subject != wantSubject {
		t.Fatalf("subject notifikasi %s = %q, want %q", eventType, subject, wantSubject)
	}
}

func TestWorkerProcessesClaimRejectedWaitlistedAndPromotedEvents(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 1)
	pengelola := token(pengelolaID, model.RolePengelola)

	rejected := c.claim(peserta(25), f.batchID, http.StatusCreated, "")
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", rejected.ID), pengelola,
		map[string]string{"status": model.ClaimRejected, "note": "berkas belum lengkap"}, http.StatusOK, "", nil)

	expectEvents(t, rejected.ID, model.EventClaimRejected)
	assertSingleClaimNotification(t, model.EventClaimRejected, rejected.ID, "Klaim BANSOS Ditolak")

	holder := c.claim(peserta(26), f.batchID, http.StatusCreated, "")
	waiting := c.claim(peserta(27), f.batchID, http.StatusCreated, "")
	if holder.Status != model.ClaimPending || waiting.Status != model.ClaimWaitlisted {
		t.Fatalf("status awal harus pending dan waitlisted, dapat %s dan %s", holder.Status, waiting.Status)
	}

	expectEvents(t, holder.ID)
	expectEvents(t, waiting.ID, model.EventClaimWaitlisted)
	assertSingleClaimNotification(t, model.EventClaimWaitlisted, waiting.ID, "Anda Masuk Daftar Tunggu")

	c.expect(http.MethodPost, fmt.Sprintf("/claims/%d/cancel", holder.ID), peserta(26), nil, http.StatusOK, "", nil)

	expectEvents(t, holder.ID)
	expectEvents(t, waiting.ID, model.EventClaimWaitlisted, model.EventClaimPromoted)
	assertSingleClaimNotification(t, model.EventClaimPromoted, waiting.ID, "Anda Mendapat Slot")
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

	psql(t, fmt.Sprintf("UPDATE batches SET opens_at = NOW() - INTERVAL '1 hour', closes_at = NOW() - INTERVAL '1 minute' WHERE id = %d", f.batchID))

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