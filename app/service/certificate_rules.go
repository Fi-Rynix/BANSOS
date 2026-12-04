package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"bansos-backend/app/model"
	"bansos-backend/helper"
)

func ValidateCertificateEligibility(claim *model.Claim, progress *model.Progress, moduleLessons, moduleQuizzes []string) error {
	if claim.Status != model.ClaimApproved {
		return helper.Conflict("hanya klaim yang disetujui yang dapat diterbitkan sertifikat")
	}

	if !IsModuleCompleted(progress.CompletedLessons, moduleLessons) {
		return helper.Conflict("peserta belum menyelesaikan seluruh lesson di modul ini")
	}

	if CountPassedQuizzes(progress.QuizScores, moduleQuizzes) != len(moduleQuizzes) {
		return helper.Conflict(fmt.Sprintf("peserta belum lulus seluruh kuis di modul ini (skor minimal %d)", PassingQuizScore))
	}

	return nil
}

func GenerateSerial(moduleCode string) (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate serial: %w", err)
	}
	randomStr := strings.ToUpper(hex.EncodeToString(b))
	year := time.Now().Year()
	return fmt.Sprintf("BANSOS-%s-%d-%s", moduleCode, year, randomStr), nil
}