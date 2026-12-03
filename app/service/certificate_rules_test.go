package service

import (
	"strings"
	"testing"

	"bansos-backend/app/model"
	"bansos-backend/helper"
)

func TestGenerateSerial(t *testing.T) {
	serial, err := GenerateSerial("GO-101")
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
			name:     "sukses",
			claim:    model.Claim{Status: model.ClaimApproved},
			progress: model.Progress{CompletedLessons: lessons},
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateCertificateEligibility(&tt.claim, &tt.progress, lessons)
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