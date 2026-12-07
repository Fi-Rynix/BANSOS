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

func assertSingleCertificateOutboxAndNotification(t *testing.T, eventType, serial string, userID int, wantSubject string) string {
	t.Helper()

	countBySerial := psql(t, fmt.Sprintf(
		"SELECT count(*) FROM outbox WHERE event_type = '%s' AND payload->>'serial' = '%s'",
		eventType, serial,
	))
	if countBySerial != "1" {
		t.Fatalf("event %s untuk serial %s harus tepat 1 di outbox, dapat %s", eventType, serial, countBySerial)
	}

	outboxID := psql(t, fmt.Sprintf(
		"SELECT id FROM outbox WHERE event_type = '%s' AND payload->>'serial' = '%s'",
		eventType, serial,
	))

	countByUser := psql(t, fmt.Sprintf(
		"SELECT count(*) FROM outbox WHERE event_type = '%s' AND (payload->>'user_id')::int = %d AND id >= %s",
		eventType, userID, outboxID,
	))
	if countByUser != "1" {
		t.Fatalf("event %s untuk user %d harus tepat 1 di outbox, dapat %s", eventType, userID, countByUser)
	}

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

	totalNotifByOutbox := psql(t, fmt.Sprintf(
		"SELECT count(*) FROM notifications WHERE outbox_id = %s",
		outboxID,
	))
	if totalNotifByOutbox != "1" {
		t.Fatalf("total baris notifikasi untuk outbox %s (%s) harus tepat 1, dapat %s", outboxID, eventType, totalNotifByOutbox)
	}

	totalNotifByUser := psql(t, fmt.Sprintf(
		"SELECT count(*) FROM notifications WHERE user_id = %d AND subject = '%s' AND outbox_id >= %s",
		userID, wantSubject, outboxID,
	))
	if totalNotifByUser != "1" {
		t.Fatalf("total notifikasi %q untuk user %d harus tepat 1, dapat %s", wantSubject, userID, totalNotifByUser)
	}

	return outboxID
}

func TestCertificateIssueAuthorizationAndValidation(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putContent(c, f, "l1")
	pes := peserta(20)
	pengelola := token(pengelolaID, model.RolePengelola)

	cl := c.claim(pes, f.batchID, http.StatusCreated, "")
	issueBody := map[string]int{"claim_id": cl.ID}

	c.expect(http.MethodPost, "/certificates", "", issueBody, http.StatusUnauthorized, "UNAUTHORIZED", nil)
	c.expect(http.MethodPost, "/certificates", pes, issueBody, http.StatusForbidden, "FORBIDDEN", nil)

	env := c.expect(http.MethodPost, "/certificates", pengelola, map[string]int{"claim_id": 0}, http.StatusUnprocessableEntity, "VALIDATION_ERROR", nil)
	if env.Fields["claim_id"] == "" {
		t.Fatalf("fields harus memuat claim_id, dapat %v", env.Fields)
	}
	c.expect(http.MethodPost, "/certificates", pengelola, map[string]int{"claim_id": 999999999}, http.StatusNotFound, "NOT_FOUND", nil)

	c.expect(http.MethodPost, "/certificates", pengelola, issueBody, http.StatusConflict, "CONFLICT", nil)

	c.approve(cl.ID)
	c.expect(http.MethodPost, "/certificates", pengelola, issueBody, http.StatusConflict, "CONFLICT", nil)
}

func TestCertificateLifecycleOutboxAndPublicVerify(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putQuizContent(c, f)
	pes := peserta(21)
	otherPes := peserta(22)
	pengelola := token(pengelolaID, model.RolePengelola)

	cl := c.claim(pes, f.batchID, http.StatusCreated, "")
	c.approve(cl.ID)
	c.completeLesson(pes, f.moduleID, "l1", http.StatusOK, "")
	c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 1, "q2": 1, "q3": 1, "q4": 1}, http.StatusOK, "")

	var issued model.Certificate
	c.expect(http.MethodPost, "/certificates", pengelola, map[string]int{"claim_id": cl.ID}, http.StatusCreated, "", &issued)
	if issued.ID < 1 || !strings.HasPrefix(issued.Serial, "BANSOS-") || issued.Status != "issued" || issued.IssuedAt == nil {
		t.Fatalf("data sertifikat terbit tidak valid: %+v", issued)
	}
	c.expect(http.MethodPost, "/certificates", pengelola, map[string]int{"claim_id": cl.ID}, http.StatusConflict, "CONFLICT", nil)

	issueOutboxID := assertSingleCertificateOutboxAndNotification(
		t, model.EventCertificateIssued, issued.Serial, pesertaBase+21, "Sertifikat BANSOS Terbit",
	)
	payloadRow := psql(t, fmt.Sprintf(
		"SELECT payload->>'user_id', payload->>'module_name' FROM outbox WHERE id = %s",
		issueOutboxID,
	))
	parts := strings.Split(payloadRow, "|")
	if len(parts) != 2 || parts[0] != fmt.Sprint(pesertaBase+21) || parts[1] != "Modul Uji Integrasi War" {
		t.Fatalf("payload outbox certificate.issued tidak sesuai: %q", payloadRow)
	}

	c.expect(http.MethodPost, "/certificates", pengelola, map[string]int{"claim_id": cl.ID}, http.StatusConflict, "CONFLICT", nil)
	assertSingleCertificateOutboxAndNotification(
		t, model.EventCertificateIssued, issued.Serial, pesertaBase+21, "Sertifikat BANSOS Terbit",
	)

	c.expect(http.MethodGet, "/certificates/mine", "", nil, http.StatusUnauthorized, "UNAUTHORIZED", nil)
	var mine []model.Certificate
	c.expect(http.MethodGet, "/certificates/mine", pes, nil, http.StatusOK, "", &mine)
	found := false
	for _, item := range mine {
		if item.Serial == issued.Serial {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("sertifikat %s tidak muncul di GET /certificates/mine", issued.Serial)
	}

	var otherMine []model.Certificate
	c.expect(http.MethodGet, "/certificates/mine", otherPes, nil, http.StatusOK, "", &otherMine)
	for _, item := range otherMine {
		if item.Serial == issued.Serial {
			t.Fatalf("sertifikat peserta lain bocor di GET /certificates/mine")
		}
	}

	var verified model.CertificateResponse
	c.expect(http.MethodGet, "/certificates/verify/"+issued.Serial, "", nil, http.StatusOK, "", &verified)
	if verified.Serial != issued.Serial || verified.Status != "issued" || verified.UserName == "" || verified.Module == "" || verified.IssuedAt == "" {
		t.Fatalf("respons verifikasi publik tidak lengkap: %+v", verified)
	}
	c.expect(http.MethodGet, "/certificates/verify/BANSOS-TIDAK-ADA-0000", "", nil, http.StatusNotFound, "NOT_FOUND", nil)

	c.expect(http.MethodPatch, fmt.Sprintf("/certificates/%d/revoke", issued.ID), "", nil, http.StatusUnauthorized, "UNAUTHORIZED", nil)
	c.expect(http.MethodPatch, fmt.Sprintf("/certificates/%d/revoke", issued.ID), pes, nil, http.StatusForbidden, "FORBIDDEN", nil)
	c.expect(http.MethodPatch, "/certificates/999999999/revoke", pengelola, nil, http.StatusNotFound, "NOT_FOUND", nil)

	var revoked model.Certificate
	c.expect(http.MethodPatch, fmt.Sprintf("/certificates/%d/revoke", issued.ID), pengelola, nil, http.StatusOK, "", &revoked)
	if revoked.Status != "revoked" || revoked.RevokedAt == nil {
		t.Fatalf("sertifikat harus berstatus revoked dengan revoked_at: %+v", revoked)
	}

	c.expect(http.MethodPatch, fmt.Sprintf("/certificates/%d/revoke", issued.ID), pengelola, nil, http.StatusConflict, "CONFLICT", nil)
	assertSingleCertificateOutboxAndNotification(
		t, model.EventCertificateRevoked, issued.Serial, pesertaBase+21, "Sertifikat BANSOS Dicabut",
	)

	c.expect(http.MethodPatch, fmt.Sprintf("/certificates/%d/revoke", issued.ID), pengelola, nil, http.StatusConflict, "CONFLICT", nil)
	assertSingleCertificateOutboxAndNotification(
		t, model.EventCertificateRevoked, issued.Serial, pesertaBase+21, "Sertifikat BANSOS Dicabut",
	)

	var verifiedRevoked model.CertificateResponse
	c.expect(http.MethodGet, "/certificates/verify/"+issued.Serial, "", nil, http.StatusOK, "", &verifiedRevoked)
	if verifiedRevoked.Status != "revoked" {
		t.Fatalf("status verifikasi publik setelah revoke harus revoked, dapat %q", verifiedRevoked.Status)
	}
}