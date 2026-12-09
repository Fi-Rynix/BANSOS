package service_test

import (
	servicepkg "bansos-backend/app/service"
	"slices"
	"testing"

	"bansos-backend/app/model"
)

var sampleLessons = []string{"intro", "variabel", "fungsi", "error"}

func TestCheckLessonExists(t *testing.T) {
	if err := servicepkg.CheckLessonExists("fungsi", sampleLessons); err != nil {
		t.Fatalf("lesson ada, tidak boleh error: %v", err)
	}
	if err := servicepkg.CheckLessonExists("goroutine", sampleLessons); err == nil {
		t.Fatal("lesson tidak ada harus error")
	}
}

func TestCheckQuizScore(t *testing.T) {
	for _, s := range []int{0, 50, 100} {
		if err := servicepkg.CheckQuizScore(s); err != nil {
			t.Errorf("skor %d seharusnya sah: %v", s, err)
		}
	}
	for _, s := range []int{-1, 101} {
		if err := servicepkg.CheckQuizScore(s); err == nil {
			t.Errorf("skor %d seharusnya ditolak", s)
		}
	}
}

func TestCountCompletedLessonsIgnoresUnknownAndDuplicate(t *testing.T) {
	completed := []string{"intro", "intro", "lama-dihapus", "fungsi"}
	if got := servicepkg.CountCompletedLessons(completed, sampleLessons); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
}

func TestIsModuleCompleted(t *testing.T) {
	if !servicepkg.IsModuleCompleted([]string{"error", "fungsi", "variabel", "intro"}, sampleLessons) {
		t.Error("semua lesson selesai harus completed")
	}
	if servicepkg.IsModuleCompleted([]string{"intro"}, sampleLessons) {
		t.Error("baru satu lesson belum completed")
	}
	if servicepkg.IsModuleCompleted(nil, nil) {
		t.Error("modul tanpa lesson tidak boleh dianggap completed")
	}
}

func TestSummarizeProgress(t *testing.T) {
	p := model.Progress{UserID: 1, ModuleID: 2, CompletedLessons: []string{"intro", "fungsi", "variabel"}}
	s := servicepkg.SummarizeProgress(p, sampleLessons, nil)
	if s.TotalLessons != 4 || s.Percent != 75 || s.Completed || s.Passed {
		t.Fatalf("ringkasan salah: %+v", s)
	}
}

var sampleQuizzes = []string{"kuis-awal", "kuis-akhir"}

func TestIsQuizPassed(t *testing.T) {
	cases := map[int]bool{0: false, 74: false, 75: true, 100: true}
	for score, want := range cases {
		if got := servicepkg.IsQuizPassed(score); got != want {
			t.Errorf("IsQuizPassed(%d) = %v, want %v", score, got, want)
		}
	}
}

func TestCountPassedQuizzesIgnoresRemovedQuiz(t *testing.T) {
	scores := map[string]int{"kuis-awal": 80, "kuis-akhir": 74, "kuis-lama": 100}
	if got := servicepkg.CountPassedQuizzes(scores, sampleQuizzes); got != 1 {
		t.Fatalf("got %d, want 1", got)
	}
	if got := servicepkg.CountPassedQuizzes(nil, sampleQuizzes); got != 0 {
		t.Fatalf("skor kosong: got %d, want 0", got)
	}
}

func TestCheckQuizAnswers(t *testing.T) {
	quiz := model.Quiz{Slug: "kuis-awal", Questions: []model.Question{{ID: "q1"}, {ID: "q2"}}}

	if fields := servicepkg.CheckQuizAnswers(quiz, map[string]int{"q1": 0}); fields != nil {
		t.Fatalf("jawaban sebagian harus sah: %v", fields)
	}
	fields := servicepkg.CheckQuizAnswers(quiz, map[string]int{"q1": 0, "q9": 1})
	if _, ok := fields["answers.q9"]; !ok || len(fields) != 1 {
		t.Fatalf("ID pertanyaan asing harus ditolak: %v", fields)
	}
}

func TestSummarizeProgressPassed(t *testing.T) {
	all := []string{"intro", "variabel", "fungsi", "error"}
	cases := []struct {
		name    string
		lessons []string
		scores  map[string]int
		quizzes []string
		want    bool
	}{
		{"lesson dan kuis lengkap", all, map[string]int{"kuis-awal": 75, "kuis-akhir": 100}, sampleQuizzes, true},
		{"satu kuis di bawah 75", all, map[string]int{"kuis-awal": 75, "kuis-akhir": 74}, sampleQuizzes, false},
		{"kuis belum dikerjakan", all, map[string]int{"kuis-awal": 90}, sampleQuizzes, false},
		{"lesson belum lengkap", all[:3], map[string]int{"kuis-awal": 100, "kuis-akhir": 100}, sampleQuizzes, false},
		{"modul tanpa kuis cukup lesson", all, nil, nil, true},
	}
	for _, tc := range cases {
		p := model.Progress{CompletedLessons: tc.lessons, QuizScores: tc.scores}
		s := servicepkg.SummarizeProgress(p, sampleLessons, tc.quizzes)
		if s.Passed != tc.want {
			t.Errorf("%s: Passed = %v, want %v (%+v)", tc.name, s.Passed, tc.want, s)
		}
		if s.TotalQuizzes != len(tc.quizzes) {
			t.Errorf("%s: TotalQuizzes = %d", tc.name, s.TotalQuizzes)
		}
	}
}

func TestModuleQuizSlugs(t *testing.T) {
	content := &model.ModuleContent{Quizzes: []model.Quiz{{Slug: "kuis-awal"}, {Slug: "kuis-akhir"}}}
	if got := servicepkg.ModuleQuizSlugs(content); !slices.Equal(got, sampleQuizzes) {
		t.Fatalf("got %v", got)
	}
	if got := servicepkg.ModuleQuizSlugs(nil); got == nil || len(got) != 0 {
		t.Fatalf("konten nil harus slice kosong, bukan %v", got)
	}
}

func TestModuleLessonSlugs(t *testing.T) {
	content := &model.ModuleContent{
		Chapters: []model.Chapter{
			{Title: "Dasar", Lessons: []model.Lesson{{Slug: "intro"}, {Slug: "variabel"}}},
			{Title: "Kosong"},
			{Title: "Lanjut", Lessons: []model.Lesson{{Slug: "fungsi"}}},
		},
	}

	got := servicepkg.ModuleLessonSlugs(content)
	want := []string{"intro", "variabel", "fungsi"}
	if !slices.Equal(got, want) {
		t.Fatalf("ModuleLessonSlugs = %v, want %v", got, want)
	}

	if got := servicepkg.ModuleLessonSlugs(nil); got == nil || len(got) != 0 {
		t.Fatalf("konten nil harus menghasilkan slice kosong, bukan %v", got)
	}
}
