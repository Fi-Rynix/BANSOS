package service_test

import (
	servicepkg "bansos-backend/app/service"
	"errors"
	"testing"

	"bansos-backend/app/model"
	"bansos-backend/helper"
)

func TestCanTransitionClaim(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{model.ClaimPending, model.ClaimApproved, true},
		{model.ClaimPending, model.ClaimWaitlisted, true},
		{model.ClaimWaitlisted, model.ClaimPending, true},
		{model.ClaimApproved, model.ClaimCancelled, true},
		{model.ClaimApproved, model.ClaimPending, false},
		{model.ClaimRejected, model.ClaimApproved, false},
		{model.ClaimCancelled, model.ClaimPending, false},
		{model.ClaimExpired, model.ClaimApproved, false},
		{model.ClaimPending, model.ClaimPending, false},
	}

	for _, tc := range cases {
		if got := servicepkg.CanTransitionClaim(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionClaim(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestIsFinalClaimStatus(t *testing.T) {
	for _, s := range []string{model.ClaimRejected, model.ClaimCancelled, model.ClaimExpired} {
		if !servicepkg.IsFinalClaimStatus(s) {
			t.Errorf("%s seharusnya final", s)
		}
	}
	for _, s := range []string{model.ClaimPending, model.ClaimApproved, model.ClaimWaitlisted} {
		if servicepkg.IsFinalClaimStatus(s) {
			t.Errorf("%s seharusnya belum final", s)
		}
	}
}

func TestSlotAccounting(t *testing.T) {
	if !servicepkg.TransitionReleasesSlot(model.ClaimPending, model.ClaimRejected) {
		t.Error("pending ke rejected harus melepas slot")
	}
	if !servicepkg.TransitionReleasesSlot(model.ClaimApproved, model.ClaimCancelled) {
		t.Error("approved ke cancelled harus melepas slot")
	}
	if servicepkg.TransitionReleasesSlot(model.ClaimWaitlisted, model.ClaimExpired) {
		t.Error("waitlisted tidak memegang slot, tidak ada yang dilepas")
	}
	if servicepkg.TransitionReleasesSlot(model.ClaimPending, model.ClaimApproved) {
		t.Error("pending ke approved tetap memegang slot")
	}
	if !servicepkg.TransitionTakesSlot(model.ClaimWaitlisted, model.ClaimPending) {
		t.Error("promosi waitlist harus mengambil slot")
	}
}

func TestCheckClaimTransitionErrors(t *testing.T) {
	var appErr *helper.AppError

	err := servicepkg.CheckClaimTransition(model.ClaimPending, "unknown")
	if !errors.As(err, &appErr) || appErr.Code != helper.CodeBadRequest {
		t.Fatalf("status tidak dikenal harus BAD_REQUEST, dapat %v", err)
	}

	err = servicepkg.CheckClaimTransition(model.ClaimRejected, model.ClaimApproved)
	if !errors.As(err, &appErr) || appErr.Code != helper.CodeConflict {
		t.Fatalf("transisi terlarang harus CONFLICT, dapat %v", err)
	}

	if err := servicepkg.CheckClaimTransition(model.ClaimPending, model.ClaimApproved); err != nil {
		t.Fatalf("transisi sah tidak boleh error: %v", err)
	}
}

func TestCheckUserCancel(t *testing.T) {
	var appErr *helper.AppError
	claim := &model.Claim{ID: 1, UserID: 7, Status: model.ClaimPending}

	err := servicepkg.CheckUserCancel(claim, 8)
	if !errors.As(err, &appErr) || appErr.Code != helper.CodeNotFound {
		t.Fatalf("klaim milik orang lain harus NOT_FOUND, dapat %v", err)
	}

	if err := servicepkg.CheckUserCancel(claim, 7); err != nil {
		t.Fatalf("pemilik boleh membatalkan klaim pending: %v", err)
	}

	claim.Status = model.ClaimRejected
	err = servicepkg.CheckUserCancel(claim, 7)
	if !errors.As(err, &appErr) || appErr.Code != helper.CodeConflict {
		t.Fatalf("klaim rejected tidak bisa dibatalkan, dapat %v", err)
	}
}

func TestDecisionNoteOnlyForRejection(t *testing.T) {
	if got := servicepkg.ClaimDecisionNote(model.ClaimRejected, "berkas tidak lengkap"); got != "berkas tidak lengkap" {
		t.Errorf("catatan penolakan harus diteruskan, dapat %q", got)
	}
	if got := servicepkg.ClaimDecisionNote(model.ClaimApproved, "catatan internal"); got != "" {
		t.Errorf("catatan approve tidak boleh diteruskan, dapat %q", got)
	}
}

func TestClaimDecisionEventType(t *testing.T) {
	cases := []struct {
		to        string
		wantEvent string
		wantOK    bool
	}{
		{model.ClaimApproved, model.EventClaimApproved, true},
		{model.ClaimRejected, model.EventClaimRejected, true},
		{model.ClaimCancelled, "", false},
		{model.ClaimExpired, "", false},
		{model.ClaimWaitlisted, model.EventClaimWaitlisted, true},
		{model.ClaimPending, "", false},
	}

	for _, tc := range cases {
		event, ok := servicepkg.ClaimDecisionEventType(tc.to)
		if event != tc.wantEvent || ok != tc.wantOK {
			t.Errorf("ClaimDecisionEventType(%s) = (%q, %v), want (%q, %v)", tc.to, event, ok, tc.wantEvent, tc.wantOK)
		}
	}
}
