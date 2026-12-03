//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"bansos-backend/app/model"
)

func putContent(c *client, f fixture, slugs ...string) {
	c.t.Helper()
	lessons := make([]map[string]string, 0, len(slugs))
	for _, s := range slugs {
		lessons = append(lessons, map[string]string{"slug": s, "title": "Lesson " + s, "body": "isi " + s})
	}
	c.expect(http.MethodPut, fmt.Sprintf("/modules/%d/content", f.moduleID), f.admin, map[string]any{
		"title":    "Konten Uji Integrasi Progres",
		"chapters": []map[string]any{{"title": "Bab 1", "lessons": lessons}},
	}, http.StatusOK, "", nil)
}

func (c *client) approve(claimID int) {
	c.t.Helper()
	c.expect(http.MethodPatch, fmt.Sprintf("/claims/%d/status", claimID), token(pengelolaID, model.RolePengelola),
		map[string]string{"status": model.ClaimApproved}, http.StatusOK, "", nil)
}

func (c *client) completeLesson(tok string, moduleID int, slug string, wantStatus int, wantCode string) model.ProgressSummary {
	c.t.Helper()
	var p model.ProgressSummary
	var out any
	if wantStatus == http.StatusOK {
		out = &p
	}
	c.expect(http.MethodPost, fmt.Sprintf("/me/progress/%d/lessons", moduleID), tok, map[string]string{"lesson_slug": slug}, wantStatus, wantCode, out)
	return p
}

func TestProgressRequiresApprovedClaim(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putContent(c, f, "l1")
	pes := peserta(6)

	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), "", nil, http.StatusUnauthorized, "UNAUTHORIZED", nil)
	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), token(pengelolaID, model.RolePengelola), nil, http.StatusForbidden, "FORBIDDEN", nil)

	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), pes, nil, http.StatusForbidden, "FORBIDDEN", nil)
	cl := c.claim(pes, f.batchID, http.StatusCreated, "")
	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), pes, nil, http.StatusForbidden, "FORBIDDEN", nil)
	c.completeLesson(pes, f.moduleID, "l1", http.StatusForbidden, "FORBIDDEN")

	c.approve(cl.ID)
	var p model.ProgressSummary
	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), pes, nil, http.StatusOK, "", &p)
	if p.TotalLessons != 1 || p.Percent != 0 || p.Completed {
		t.Fatalf("progres awal harus 0 dari 1 lesson, dapat %+v", p)
	}

	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), peserta(7), nil, http.StatusForbidden, "FORBIDDEN", nil)
}

func TestProgressCompleteLessonFlow(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putContent(c, f, "l1", "l2")
	pes := peserta(8)
	c.approve(c.claim(pes, f.batchID, http.StatusCreated, "").ID)

	env := c.expect(http.MethodPost, fmt.Sprintf("/me/progress/%d/lessons", f.moduleID), pes, map[string]string{"lesson_slug": "ada spasi"}, http.StatusUnprocessableEntity, "VALIDATION_ERROR", nil)
	if env.Fields["lesson_slug"] == "" {
		t.Fatalf("fields harus memuat lesson_slug, dapat %v", env.Fields)
	}
	c.completeLesson(pes, f.moduleID, "tidak-ada", http.StatusNotFound, "NOT_FOUND")

	first := c.completeLesson(pes, f.moduleID, "l1", http.StatusOK, "")
	if first.Percent != 50 || first.Completed {
		t.Fatalf("setelah l1 progres harus 50 persen, dapat %+v", first)
	}
	again := c.completeLesson(pes, f.moduleID, "l1", http.StatusOK, "")
	if again.Percent != 50 || len(again.CompletedLessons) != 1 {
		t.Fatalf("menandai l1 dua kali harus idempoten, dapat %+v", again)
	}

	done := c.completeLesson(pes, f.moduleID, "l2", http.StatusOK, "")
	if done.Percent != 100 || !done.Completed || done.ModuleTitle == "" {
		t.Fatalf("setelah l2 modul harus selesai dengan judul, dapat %+v", done)
	}

	var list []model.ProgressSummary
	c.expect(http.MethodGet, "/me/progress", pes, nil, http.StatusOK, "", &list)
	found := false
	for _, item := range list {
		if item.ModuleID == f.moduleID {
			found = true
			if !item.Completed {
				t.Fatalf("ringkasan modul %d harus completed, dapat %+v", f.moduleID, item)
			}
		}
	}
	if !found {
		t.Fatalf("modul %d tidak ada di GET /me/progress", f.moduleID)
	}
}

func TestProgressConcurrentLessons(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	slugs := []string{"c1", "c2", "c3", "c4", "c5"}
	putContent(c, f, slugs...)
	pes := peserta(9)
	c.approve(c.claim(pes, f.batchID, http.StatusCreated, "").ID)

	var wg sync.WaitGroup
	statuses := make(chan int, len(slugs)*2)
	for _, slug := range append(slugs, slugs...) {
		wg.Add(1)
		go func(slug string) {
			defer wg.Done()
			body, _ := json.Marshal(map[string]string{"lesson_slug": slug})
			req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/me/progress/%d/lessons", c.base, f.moduleID), bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+pes)
			req.Header.Set("Content-Type", "application/json")
			resp, err := c.http.Do(req)
			if err != nil {
				statuses <- 0
				return
			}
			resp.Body.Close()
			statuses <- resp.StatusCode
		}(slug)
	}
	wg.Wait()
	close(statuses)
	for s := range statuses {
		if s != http.StatusOK {
			t.Fatalf("request serentak harus 200, dapat %d", s)
		}
	}

	var p model.ProgressSummary
	c.expect(http.MethodGet, fmt.Sprintf("/me/progress/%d", f.moduleID), pes, nil, http.StatusOK, "", &p)
	if len(p.CompletedLessons) != len(slugs) || p.Percent != 100 || !p.Completed {
		t.Fatalf("10 request serentak untuk 5 lesson harus menghasilkan 5 lesson tanpa duplikat, dapat %+v", p)
	}
}
