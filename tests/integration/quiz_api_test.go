//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"bansos-backend/app/model"
)

// putQuizContent memasang satu lesson dan satu kuis empat soal; kunci jawaban
// tiap soal adalah index 1.
func putQuizContent(c *client, f fixture) {
	c.t.Helper()
	questions := make([]map[string]any, 0, 4)
	for i := 1; i <= 4; i++ {
		questions = append(questions, map[string]any{
			"id":      fmt.Sprintf("q%d", i),
			"text":    fmt.Sprintf("Soal %d", i),
			"options": []string{"a", "b", "c"},
			"answer":  1,
		})
	}
	c.expect(http.MethodPut, fmt.Sprintf("/modules/%d/content", f.moduleID), f.admin, map[string]any{
		"title":    "Konten Uji Integrasi Kuis",
		"chapters": []map[string]any{{"title": "Bab 1", "lessons": []map[string]string{{"slug": "l1", "title": "Lesson 1", "body": "isi"}}}},
		"quizzes":  []map[string]any{{"slug": "kuis-akhir", "title": "Kuis Akhir", "questions": questions}},
	}, http.StatusOK, "", nil)
}

func (c *client) submitQuiz(tok string, moduleID int, slug string, answers map[string]int, wantStatus int, wantCode string) model.QuizResult {
	c.t.Helper()
	var r model.QuizResult
	var out any
	if wantStatus == http.StatusOK {
		out = &r
	}
	c.expect(http.MethodPost, fmt.Sprintf("/me/progress/%d/quizzes", moduleID), tok,
		map[string]any{"quiz_slug": slug, "answers": answers}, wantStatus, wantCode, out)
	return r
}

func TestQuizAnswerKeyHidden(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putQuizContent(c, f)

	status, env := c.do(http.MethodGet, fmt.Sprintf("/modules/%d/content", f.moduleID), peserta(11), nil)
	if status != http.StatusOK {
		t.Fatalf("peserta harus bisa membaca konten, dapat %d", status)
	}
	if strings.Contains(string(env.Data), `"answer"`) {
		t.Fatalf("kunci jawaban bocor di GET konten: %s", env.Data)
	}
}

func TestQuizSubmitFlow(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putQuizContent(c, f)
	pes := peserta(12)
	all := map[string]int{"q1": 1, "q2": 1, "q3": 1, "q4": 1}
	pengelola := token(pengelolaID, model.RolePengelola)

	c.submitQuiz(pes, f.moduleID, "kuis-akhir", all, http.StatusForbidden, "FORBIDDEN")
	cl := c.claim(pes, f.batchID, http.StatusCreated, "")
	c.approve(cl.ID)
	issue := map[string]int{"claim_id": cl.ID}

	c.submitQuiz(pes, f.moduleID, "tidak-ada", all, http.StatusNotFound, "NOT_FOUND")
	c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{}, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
	c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 1, "q99": 0}, http.StatusUnprocessableEntity, "VALIDATION_ERROR")

	// 2 dari 4 benar: 50, belum lulus.
	half := c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 1, "q2": 1, "q3": 0}, http.StatusOK, "")
	if half.Score != 50 || half.BestScore != 50 || half.QuizPassed || half.PassingScore != 75 {
		t.Fatalf("2 dari 4 benar harus skor 50 belum lulus, dapat %+v", half)
	}

	// 3 dari 4 benar: tepat 75, lulus.
	pass := c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 1, "q2": 1, "q3": 1, "q4": 2}, http.StatusOK, "")
	if pass.Score != 75 || !pass.QuizPassed || pass.Progress.PassedQuizzes != 1 {
		t.Fatalf("skor 75 harus lulus, dapat %+v", pass)
	}
	if pass.Progress.Passed {
		t.Fatalf("lesson belum selesai, modul belum boleh lulus: %+v", pass.Progress)
	}

	// Percobaan lebih buruk tidak menurunkan skor terbaik.
	worse := c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 0}, http.StatusOK, "")
	if worse.Score != 0 || worse.BestScore != 75 || !worse.QuizPassed {
		t.Fatalf("skor terbaik harus tetap 75, dapat %+v", worse)
	}

	done := c.completeLesson(pes, f.moduleID, "l1", http.StatusOK, "")
	if !done.Completed || !done.Passed || done.TotalQuizzes != 1 {
		t.Fatalf("lesson lengkap dan kuis lulus harus passed, dapat %+v", done)
	}
	c.expect(http.MethodPost, "/certificates", pengelola, issue, http.StatusCreated, "", nil)
}

func TestCertificateRequiresPassedQuiz(t *testing.T) {
	c := newClient(t)
	f := setupWar(c, 2)
	putQuizContent(c, f)
	pes := peserta(13)
	pengelola := token(pengelolaID, model.RolePengelola)
	cl := c.claim(pes, f.batchID, http.StatusCreated, "")
	c.approve(cl.ID)
	issue := map[string]int{"claim_id": cl.ID}

	c.completeLesson(pes, f.moduleID, "l1", http.StatusOK, "")
	c.expect(http.MethodPost, "/certificates", pengelola, issue, http.StatusConflict, "CONFLICT", nil)

	c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 1, "q2": 1}, http.StatusOK, "")
	c.expect(http.MethodPost, "/certificates", pengelola, issue, http.StatusConflict, "CONFLICT", nil)

	c.submitQuiz(pes, f.moduleID, "kuis-akhir", map[string]int{"q1": 1, "q2": 1, "q3": 1, "q4": 1}, http.StatusOK, "")
	c.expect(http.MethodPost, "/certificates", pengelola, issue, http.StatusCreated, "", nil)
}
