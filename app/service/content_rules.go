package service

import (
	"fmt"

	"bansos-backend/app/model"
)

func CalculateQuizScore(quiz model.Quiz, answers map[string]int) int {
	if len(quiz.Questions) == 0 {
		return 0
	}
	correctCount := 0
	for _, q := range quiz.Questions {
		if userAnswer, ok := answers[q.ID]; ok && userAnswer == q.Answer {
			correctCount++
		}
	}
	return (correctCount * 100) / len(quiz.Questions)
}

func FindQuizBySlug(content *model.ModuleContent, quizSlug string) (*model.Quiz, bool) {
	if content == nil {
		return nil, false
	}
	for i := range content.Quizzes {
		if content.Quizzes[i].Slug == quizSlug {
			return &content.Quizzes[i], true
		}
	}
	return nil, false
}

func ValidateModuleQuizzes(quizzes []model.Quiz) map[string]string {
	fields := make(map[string]string)
	seenQuiz := make(map[string]struct{}, len(quizzes))

	for qi, quiz := range quizzes {
		if _, exists := seenQuiz[quiz.Slug]; exists {
			fields[fmt.Sprintf("quizzes[%d].slug", qi)] = "slug kuis duplikat dalam modul ini"
		}
		seenQuiz[quiz.Slug] = struct{}{}

		seenQuestion := make(map[string]struct{}, len(quiz.Questions))
		for qsi, q := range quiz.Questions {
			if _, exists := seenQuestion[q.ID]; exists {
				fields[fmt.Sprintf("quizzes[%d].questions[%d].id", qi, qsi)] = "id pertanyaan duplikat dalam kuis ini"
			}
			seenQuestion[q.ID] = struct{}{}

			if q.Answer < 0 || q.Answer >= len(q.Options) {
				fields[fmt.Sprintf("quizzes[%d].questions[%d].answer", qi, qsi)] = "index jawaban di luar rentang opsi"
			}
		}
	}

	if len(fields) == 0 {
		return nil
	}
	return fields
}	