package service_test

import (
	servicepkg "bansos-backend/app/service"
	"testing"

	"bansos-backend/app/model"
)

func TestCalculateQuizScore(t *testing.T) {
	quiz := model.Quiz{
		Slug:  "kuis-1",
		Title: "Kuis Dasar",
		Questions: []model.Question{
			{ID: "q1", Options: []string{"A", "B"}, Answer: 1},
			{ID: "q2", Options: []string{"A", "B"}, Answer: 0},
			{ID: "q3", Options: []string{"A", "B"}, Answer: 1},
		},
	}

	if got := servicepkg.CalculateQuizScore(quiz, map[string]int{"q1": 1, "q2": 0, "q3": 1}); got != 100 {
		t.Fatalf("expected 100, got %d", got)
	}
	if got := servicepkg.CalculateQuizScore(quiz, map[string]int{"q1": 1, "q2": 1}); got != 33 {
		t.Fatalf("expected 33, got %d", got)
	}
	if got := servicepkg.CalculateQuizScore(model.Quiz{}, map[string]int{"q1": 0}); got != 0 {
		t.Fatalf("expected 0 untuk kuis kosong, got %d", got)
	}
}

func TestFindQuizBySlug(t *testing.T) {
	content := &model.ModuleContent{
		Quizzes: []model.Quiz{
			{Slug: "kuis-awal", Title: "Awal"},
			{Slug: "kuis-akhir", Title: "Akhir"},
		},
	}

	q, ok := servicepkg.FindQuizBySlug(content, "kuis-akhir")
	if !ok || q == nil || q.Title != "Akhir" {
		t.Fatalf("expected menemukan kuis-akhir, got %+v (ok=%v)", q, ok)
	}
	if _, ok := servicepkg.FindQuizBySlug(content, "tidak-ada"); ok {
		t.Fatal("expected false untuk slug tidak ditemukan")
	}
	if _, ok := servicepkg.FindQuizBySlug(nil, "kuis-awal"); ok {
		t.Fatal("expected false untuk content nil")
	}
}

func TestValidateModuleQuizzes(t *testing.T) {
	valid := []model.Quiz{
		{
			Slug:  "q-1",
			Title: "Kuis 1",
			Questions: []model.Question{
				{ID: "1", Text: "Tanya?", Options: []string{"Ya", "Tidak"}, Answer: 1},
			},
		},
	}
	if errs := servicepkg.ValidateModuleQuizzes(valid); errs != nil {
		t.Fatalf("expected nil error, got %+v", errs)
	}

	invalid := []model.Quiz{
		{
			Slug:  "q-1",
			Title: "Kuis 1",
			Questions: []model.Question{
				{ID: "1", Text: "Out of range", Options: []string{"A", "B"}, Answer: 2},
				{ID: "1", Text: "Duplicate ID", Options: []string{"A", "B"}, Answer: 0},
			},
		},
		{
			Slug:  "q-1",
			Title: "Duplicate Slug",
			Questions: []model.Question{
				{ID: "1", Text: "Valid", Options: []string{"A", "B"}, Answer: 0},
			},
		},
	}
	errs := servicepkg.ValidateModuleQuizzes(invalid)
	if len(errs) != 3 {
		t.Fatalf("expected 3 validation errors, got %+v", errs)
	}
}
