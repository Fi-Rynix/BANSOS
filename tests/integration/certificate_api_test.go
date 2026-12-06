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

func waitNotificationSent(t *testing.T, outboxID string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		sent := psql(t, fmt.Sprintf("SELECT count(*) FROM notifications WHERE outbox_id = %s AND sent_at IS NOT NULL", outboxID))
		if sent == "1" {
			return
		}
		if time.Now().After(deadline) {
			published := psql(t, fmt.Sprintf("SELECT published_at IS NOT NULL FROM outbox WHERE id = %s", outboxID))
			t.Fatalf("worker belum mengirim notifikasi untuk outbox %s dalam 20 detik (published=%s)", outboxID, published)
		}
		time.Sleep(500 * time.Millisecond)
	}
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

	outboxRow := psql(t, fmt.Sprintf(
		"SELECT id, payload->>'user_id', payload->>'module_name' FROM outbox WHERE event_type = '%s' AND payload->>'serial' = '%s'",
		model.EventCertificateIssued, issued.Serial,
	))
	parts := strings.Split(outboxRow, "|")
	if len(parts) != 3 || parts[1] != fmt.Sprint(pesertaBase+21) || parts[2] != "Modul Uji Integrasi War" {
		t.Fatalf("payload outbox certificate.issued tidak sesuai: %q", outboxRow)
	}
	waitNotificationSent(t, parts[0])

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

	revokeOutboxID := psql(t, fmt.Sprintf(
		"SELECT id FROM outbox WHERE event_type = '%s' AND payload->>'serial' = '%s'",
		model.EventCertificateRevoked, issued.Serial,
	))
	if revokeOutboxID == "" {
		t.Fatalf("event certificate.revoked tidak ditemukan di outbox untuk serial %s", issued.Serial)
	}
	waitNotificationSent(t, revokeOutboxID)

	var verifiedRevoked model.CertificateResponse
	c.expect(http.MethodGet, "/certificates/verify/"+issued.Serial, "", nil, http.StatusOK, "", &verifiedRevoked)
	if verifiedRevoked.Status != "revoked" {
		t.Fatalf("status verifikasi publik setelah revoke harus revoked, dapat %q", verifiedRevoked.Status)
	}
}