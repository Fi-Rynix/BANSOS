package service_test

import (
	servicepkg "bansos-backend/app/service"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/hibiken/asynq"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

type stubNotificationTxRunner struct{}

func (s *stubNotificationTxRunner) WithTxOnce(ctx context.Context, fn func(tx repository.DBTX) error) error {
	return fn(nil)
}

type stubUserContactFetcher struct {
	fn func(ctx context.Context, userID int) (string, string, error)
}

func (s *stubUserContactFetcher) GetContact(ctx context.Context, userID int) (string, string, error) {
	return s.fn(ctx, userID)
}

type stubNotificationRepo struct {
	claimFn    func(ctx context.Context, n model.Notification) (bool, error)
	markSentFn func(ctx context.Context, outboxID int64, userID int) error
}

func (s *stubNotificationRepo) WithTx(tx repository.DBTX) repository.NotificationRepository {
	return s
}

func (s *stubNotificationRepo) Claim(ctx context.Context, n model.Notification) (bool, error) {
	if s.claimFn == nil {
		return true, nil
	}
	return s.claimFn(ctx, n)
}

func (s *stubNotificationRepo) MarkSent(ctx context.Context, outboxID int64, userID int) error {
	if s.markSentFn == nil {
		return nil
	}
	return s.markSentFn(ctx, outboxID, userID)
}

func (s *stubNotificationRepo) FindByUser(ctx context.Context, userID, limit int) ([]model.Notification, error) {
	return nil, nil
}

type stubMailer struct {
	sendFn func(ctx context.Context, msg model.Message) error
}

func (s *stubMailer) Send(ctx context.Context, msg model.Message) error {
	if s.sendFn == nil {
		return nil
	}
	return s.sendFn(ctx, msg)
}

func makeNotificationTask(t *testing.T, outboxID int64, eventType string, payload any) *asynq.Task {
	t.Helper()
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	jobBytes, err := json.Marshal(model.NotificationJob{
		OutboxID:  outboxID,
		EventType: eventType,
		Payload:   rawPayload,
	})
	if err != nil {
		t.Fatalf("marshal job: %v", err)
	}
	return asynq.NewTask(model.TaskSendNotification, jobBytes)
}

func TestNotificationWorker_HandleSend_Success(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	cases := []struct {
		name        string
		eventType   string
		payload     any
		wantSubject string
		wantBody    string
	}{
		{
			name:      "claim.approved",
			eventType: model.EventClaimApproved,
			payload: model.ClaimDecisionEvent{
				UserID:     900412,
				ClaimID:    31,
				ModuleName: "Dasar Pemrograman Go",
				Status:     model.ClaimApproved,
			},
			wantSubject: "Klaim BANSOS Disetujui",
			wantBody:    "Halo Budi, klaim Anda untuk modul Dasar Pemrograman Go telah disetujui.",
		},
		{
			name:      "claim.rejected dengan alasan",
			eventType: model.EventClaimRejected,
			payload: model.ClaimDecisionEvent{
				UserID:     900412,
				ClaimID:    31,
				ModuleName: "Dasar Pemrograman Go",
				Status:     model.ClaimRejected,
				Note:       "berkas tidak lengkap",
			},
			wantSubject: "Klaim BANSOS Ditolak",
			wantBody:    "Halo Budi, klaim Anda untuk modul Dasar Pemrograman Go ditolak. Alasan: berkas tidak lengkap.",
		},
		{
			name:      "claim.rejected tanpa alasan",
			eventType: model.EventClaimRejected,
			payload: model.ClaimDecisionEvent{
				UserID:     900412,
				ClaimID:    31,
				ModuleName: "Dasar Pemrograman Go",
				Status:     model.ClaimRejected,
			},
			wantSubject: "Klaim BANSOS Ditolak",
			wantBody:    "Halo Budi, klaim Anda untuk modul Dasar Pemrograman Go ditolak.",
		},
		{
			name:      "claim.rejected note spasi saja diperlakukan kosong",
			eventType: model.EventClaimRejected,
			payload: model.ClaimDecisionEvent{
				UserID:     900412,
				ClaimID:    31,
				ModuleName: "Dasar Pemrograman Go",
				Status:     model.ClaimRejected,
				Note:       "   ",
			},
			wantSubject: "Klaim BANSOS Ditolak",
			wantBody:    "Halo Budi, klaim Anda untuk modul Dasar Pemrograman Go ditolak.",
		},
		{
			name:      "claim.waitlisted",
			eventType: model.EventClaimWaitlisted,
			payload: model.ClaimDecisionEvent{
				UserID:     900412,
				ClaimID:    32,
				ModuleName: "Dasar Pemrograman Go",
				Status:     model.ClaimWaitlisted,
			},
			wantSubject: "Anda Masuk Daftar Tunggu",
			wantBody:    "Halo Budi, kuota modul Dasar Pemrograman Go sudah penuh. Klaim Anda masuk daftar tunggu dan akan diproses otomatis bila ada slot kosong.",
		},
		{
			name:      "claim.promoted",
			eventType: model.EventClaimPromoted,
			payload: model.ClaimDecisionEvent{
				UserID:     900412,
				ClaimID:    32,
				ModuleName: "Dasar Pemrograman Go",
				Status:     model.ClaimPending,
			},
			wantSubject: "Anda Mendapat Slot",
			wantBody:    "Halo Budi, ada slot kosong di modul Dasar Pemrograman Go. Klaim Anda sekarang menunggu verifikasi pengelola.",
		},
		{
			name:      "certificate.issued",
			eventType: model.EventCertificateIssued,
			payload: model.CertificateEvent{
				UserID:     900412,
				Serial:     "CERT-001",
				ModuleName: "Dasar Pemrograman Go",
			},
			wantSubject: "Sertifikat BANSOS Terbit",
			wantBody:    "Selamat Budi! Sertifikat untuk modul Dasar Pemrograman Go telah terbit dengan serial CERT-001.",
		},
		{
			name:      "certificate.revoked",
			eventType: model.EventCertificateRevoked,
			payload: model.CertificateEvent{
				UserID:     900412,
				Serial:     "CERT-001",
				ModuleName: "Dasar Pemrograman Go",
			},
			wantSubject: "Sertifikat BANSOS Dicabut",
			wantBody:    "Halo Budi, sertifikat untuk modul Dasar Pemrograman Go dengan serial CERT-001 telah dicabut.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var claimedNotif model.Notification
			var sentMsg model.Message
			var markSentOutboxID int64
			var markSentUserID int

			w := servicepkg.NewNotificationWorker(
				&stubUserContactFetcher{
					fn: func(ctx context.Context, userID int) (string, string, error) {
						if userID != 900412 {
							t.Fatalf("unexpected userID %d", userID)
						}
						return "Budi", "budi@example.com", nil
					},
				},
				&stubNotificationRepo{
					claimFn: func(ctx context.Context, n model.Notification) (bool, error) {
						claimedNotif = n
						return true, nil
					},
					markSentFn: func(ctx context.Context, outboxID int64, userID int) error {
						markSentOutboxID = outboxID
						markSentUserID = userID
						return nil
					},
				},
				&stubNotificationTxRunner{},
				&stubMailer{
					sendFn: func(ctx context.Context, msg model.Message) error {
						sentMsg = msg
						return nil
					},
				},
				logger,
			)

			task := makeNotificationTask(t, 42, tc.eventType, tc.payload)
			if err := w.HandleSend(context.Background(), task); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if claimedNotif.OutboxID != 42 || claimedNotif.UserID != 900412 || claimedNotif.Channel != "email" {
				t.Fatalf("claimed notification mismatch: %+v", claimedNotif)
			}
			if claimedNotif.Subject != tc.wantSubject || claimedNotif.Body != tc.wantBody {
				t.Fatalf("claimed subject/body = (%q, %q), want (%q, %q)",
					claimedNotif.Subject, claimedNotif.Body, tc.wantSubject, tc.wantBody)
			}
			if sentMsg.To != "budi@example.com" || sentMsg.Subject != tc.wantSubject || sentMsg.Body != tc.wantBody {
				t.Fatalf("sent message = %+v, want To=budi@example.com Subject=%q Body=%q",
					sentMsg, tc.wantSubject, tc.wantBody)
			}
			if markSentOutboxID != 42 || markSentUserID != 900412 {
				t.Fatalf("MarkSent called with (%d, %d), want (42, 900412)", markSentOutboxID, markSentUserID)
			}
		})
	}
}

func TestNotificationWorker_HandleSend_AlreadySent(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mailerCalled := false
	markSentCalled := false

	w := servicepkg.NewNotificationWorker(
		&stubUserContactFetcher{
			fn: func(ctx context.Context, userID int) (string, string, error) {
				return "Budi", "budi@example.com", nil
			},
		},
		&stubNotificationRepo{
			claimFn: func(ctx context.Context, n model.Notification) (bool, error) {
				return false, nil
			},
			markSentFn: func(ctx context.Context, outboxID int64, userID int) error {
				markSentCalled = true
				return nil
			},
		},
		&stubNotificationTxRunner{},
		&stubMailer{
			sendFn: func(ctx context.Context, msg model.Message) error {
				mailerCalled = true
				return nil
			},
		},
		logger,
	)

	task := makeNotificationTask(t, 7, model.EventClaimWaitlisted, model.ClaimDecisionEvent{
		UserID:     1,
		ClaimID:    2,
		ModuleName: "Go",
		Status:     model.ClaimWaitlisted,
	})
	if err := w.HandleSend(context.Background(), task); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mailerCalled {
		t.Fatal("mailer should not be called when notification already sent")
	}
	if markSentCalled {
		t.Fatal("MarkSent should not be called when notification already sent")
	}
}

func TestNotificationWorker_HandleSend_Errors(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("event_type tidak dikenal memakai SkipRetry", func(t *testing.T) {
		w := servicepkg.NewNotificationWorker(
			&stubUserContactFetcher{},
			&stubNotificationRepo{},
			&stubNotificationTxRunner{},
			&stubMailer{},
			logger,
		)
		task := makeNotificationTask(t, 1, "claim.unknown", map[string]any{"user_id": 1})
		err := w.HandleSend(context.Background(), task)
		if !errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("expected SkipRetry, got %v", err)
		}
	})

	t.Run("user tidak ditemukan memakai SkipRetry", func(t *testing.T) {
		w := servicepkg.NewNotificationWorker(
			&stubUserContactFetcher{
				fn: func(ctx context.Context, userID int) (string, string, error) {
					return "", "", repository.ErrNotFound
				},
			},
			&stubNotificationRepo{},
			&stubNotificationTxRunner{},
			&stubMailer{},
			logger,
		)
		task := makeNotificationTask(t, 1, model.EventClaimPromoted, model.ClaimDecisionEvent{
			UserID:     99,
			ClaimID:    1,
			ModuleName: "Go",
			Status:     model.ClaimPending,
		})
		err := w.HandleSend(context.Background(), task)
		if !errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("expected SkipRetry, got %v", err)
		}
	})

	t.Run("permanent delivery error memakai SkipRetry dan tidak MarkSent", func(t *testing.T) {
		markSentCalled := false
		w := servicepkg.NewNotificationWorker(
			&stubUserContactFetcher{
				fn: func(ctx context.Context, userID int) (string, string, error) {
					return "Budi", "budi@example.invalid", nil
				},
			},
			&stubNotificationRepo{
				markSentFn: func(ctx context.Context, outboxID int64, userID int) error {
					markSentCalled = true
					return nil
				},
			},
			&stubNotificationTxRunner{},
			&stubMailer{
				sendFn: func(ctx context.Context, msg model.Message) error {
					return fmt.Errorf("%w: invalid domain", helper.ErrPermanentDelivery)
				},
			},
			logger,
		)
		task := makeNotificationTask(t, 1, model.EventClaimRejected, model.ClaimDecisionEvent{
			UserID:     1,
			ClaimID:    1,
			ModuleName: "Go",
			Status:     model.ClaimRejected,
		})
		err := w.HandleSend(context.Background(), task)
		if !errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("expected SkipRetry, got %v", err)
		}
		if markSentCalled {
			t.Fatal("MarkSent must not be called on permanent delivery error")
		}
	})

	t.Run("temporary delivery error diteruskan untuk retry tanpa MarkSent", func(t *testing.T) {
		markSentCalled := false
		w := servicepkg.NewNotificationWorker(
			&stubUserContactFetcher{
				fn: func(ctx context.Context, userID int) (string, string, error) {
					return "Budi", "budi@example.com", nil
				},
			},
			&stubNotificationRepo{
				markSentFn: func(ctx context.Context, outboxID int64, userID int) error {
					markSentCalled = true
					return nil
				},
			},
			&stubNotificationTxRunner{},
			&stubMailer{
				sendFn: func(ctx context.Context, msg model.Message) error {
					return fmt.Errorf("%w: busy", helper.ErrTemporaryDelivery)
				},
			},
			logger,
		)
		task := makeNotificationTask(t, 1, model.EventClaimWaitlisted, model.ClaimDecisionEvent{
			UserID:     1,
			ClaimID:    1,
			ModuleName: "Go",
			Status:     model.ClaimWaitlisted,
		})
		err := w.HandleSend(context.Background(), task)
		if !errors.Is(err, helper.ErrTemporaryDelivery) || errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("expected retryable temporary error, got %v", err)
		}
		if markSentCalled {
			t.Fatal("MarkSent must not be called on temporary delivery error")
		}
	})
}
