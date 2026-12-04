package service

import (
	"slices"

	"bansos-backend/app/model"
	"bansos-backend/helper"
)

const (
	MinQuizScore     = 0
	MaxQuizScore     = 100
	PassingQuizScore = 75
)

func CheckLessonExists(lessonSlug string, moduleLessons []string) error {
	if slices.Contains(moduleLessons, lessonSlug) {
		return nil
	}
	return helper.NotFound("lesson tidak ditemukan di modul ini")
}

func CheckQuizScore(score int) error {
	if score < MinQuizScore || score > MaxQuizScore {
		return helper.BadRequest("skor kuis harus di antara 0 dan 100")
	}
	return nil
}

func CountCompletedLessons(completed, moduleLessons []string) int {
	done := make(map[string]struct{}, len(completed))
	for _, slug := range completed {
		done[slug] = struct{}{}
	}

	count := 0
	for _, slug := range moduleLessons {
		if _, ok := done[slug]; ok {
			count++
		}
	}
	return count
}

func IsModuleCompleted(completed, moduleLessons []string) bool {
	return len(moduleLessons) > 0 && CountCompletedLessons(completed, moduleLessons) == len(moduleLessons)
}

func IsQuizPassed(score int) bool {
	return score >= PassingQuizScore
}

// CountPassedQuizzes hanya menghitung kuis yang masih ada di konten modul,
// skor kuis yang sudah dihapus pengelola diabaikan.
func CountPassedQuizzes(scores map[string]int, moduleQuizzes []string) int {
	count := 0
	for _, slug := range moduleQuizzes {
		if score, ok := scores[slug]; ok && IsQuizPassed(score) {
			count++
		}
	}
	return count
}

// CheckQuizAnswers menolak ID pertanyaan yang tidak ada di kuis. Pertanyaan
// yang tidak dijawab tetap sah dan dihitung salah.
func CheckQuizAnswers(quiz model.Quiz, answers map[string]int) map[string]string {
	known := make(map[string]struct{}, len(quiz.Questions))
	for _, q := range quiz.Questions {
		known[q.ID] = struct{}{}
	}

	fields := make(map[string]string)
	for id := range answers {
		if _, ok := known[id]; !ok {
			fields["answers."+id] = "pertanyaan tidak ada di kuis ini"
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func SummarizeProgress(p model.Progress, moduleLessons, moduleQuizzes []string) model.ProgressSummary {
	total := len(moduleLessons)
	done := CountCompletedLessons(p.CompletedLessons, moduleLessons)

	percent := 0
	if total > 0 {
		percent = done * 100 / total
	}

	completed := total > 0 && done == total
	passedQuizzes := CountPassedQuizzes(p.QuizScores, moduleQuizzes)

	return model.ProgressSummary{
		Progress:      p,
		TotalLessons:  total,
		Percent:       percent,
		Completed:     completed,
		TotalQuizzes:  len(moduleQuizzes),
		PassedQuizzes: passedQuizzes,
		Passed:        completed && passedQuizzes == len(moduleQuizzes),
	}
}

func ModuleQuizSlugs(content *model.ModuleContent) []string {
	slugs := []string{}
	if content == nil {
		return slugs
	}
	for _, quiz := range content.Quizzes {
		slugs = append(slugs, quiz.Slug)
	}
	return slugs
}

func ModuleLessonSlugs(content *model.ModuleContent) []string {
	slugs := []string{}
	if content == nil {
		return slugs
	}
	for _, chapter := range content.Chapters {
		for _, lesson := range chapter.Lessons {
			slugs = append(slugs, lesson.Slug)
		}
	}
	return slugs
}
