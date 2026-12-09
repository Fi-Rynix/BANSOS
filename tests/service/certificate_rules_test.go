package service_test

import (
	servicepkg "bansos-backend/app/service"
	"strings"
	"testing"

	"bansos-backend/app/model"
	"bansos-backend/helper"
)

func TestGenerateSerial(t *testing.T) {
	serial, err := servicepkg.GenerateSerial("GO-101")
	if err != nil {
		t.Fatalf("error tidak diharapkan: %v", err)
	}
	if !strings.HasPrefix(serial, "BANSOS-GO-101-") {
		t.Errorf("format serial salah: %s", serial)
	}
	parts := strings.Split(serial, "-")
	if len(parts) != 5 {
		t.Errorf("jumlah segmen serial salah: %s", serial)
	}
}

func TestValidateCertificateEligibility(t *testing.T) {
	lessons := []string{"intro", "variabel", "fungsi"}

	tests := []struct {
		name     string
		claim    model.Claim
		progress model.Progress
		quizzes  []string
		wantErr  bool
		wantCode string
	}{
		{
			name:     "klaim pending",
			claim:    model.Claim{Status: model.ClaimPending},
			progress: model.Progress{CompletedLessons: lessons},
			wantErr:  true,
			wantCode: helper.CodeConflict,
		},
		{
			name:     "progres belum lengkap",
			claim:    model.Claim{Status: model.ClaimApproved},
			progress: model.Progress{CompletedLessons: []string{"intro"}},
			wantErr:  true,
			wantCode: helper.CodeConflict,
		},
		{
			name:     "kuis belum dikerjakan",
			claim:    model.Claim{Status: model.ClaimApproved},
			progress: model.Progress{CompletedLessons: lessons},
			quizzes:  []string{"kuis-akhir"},
			wantErr:  true,
			wantCode: helper.CodeConflict,
		},
		{
			name:     "skor kuis di bawah 75",
			claim:    model.Claim{Status: model.ClaimApproved},
			progress: model.Progress{CompletedLessons: lessons, QuizScores: map[string]int{"kuis-akhir": 74}},
			quizzes:  []string{"kuis-akhir"},
			wantErr:  true,
			wantCode: helper.CodeConflict,
		},
		{
			name:     "sukses dengan kuis lulus",
			claim:    model.Claim{Status: model.ClaimApproved},
			progress: model.Progress{CompletedLessons: lessons, QuizScores: map[string]int{"kuis-akhir": 75}},
			quizzes:  []string{"kuis-akhir"},
			wantErr:  false,
		},
		{
			name:     "sukses modul tanpa kuis",
			claim:    model.Claim{Status: model.ClaimApproved},
			progress: model.Progress{CompletedLessons: lessons},
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := servicepkg.ValidateCertificateEligibility(&tt.claim, &tt.progress, lessons, tt.quizzes)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateCertificateEligibility() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				appErr, ok := err.(*helper.AppError)
				if !ok || appErr.Code != tt.wantCode {
					t.Errorf("dapat error %v, seharusnya %s", err, tt.wantCode)
				}
			}
		})
	}
}
