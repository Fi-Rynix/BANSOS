package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/hibiken/asynq"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

type UserContactFetcher interface {
	GetContact(ctx context.Context, userID int) (name, email string, err error)
}

type NotificationTxRunner interface {
	WithTxOnce(ctx context.Context, fn func(tx repository.DBTX) error) error
}

type NotificationWorker struct {
	users         UserContactFetcher
	notifications repository.NotificationRepository
	tx            NotificationTxRunner
	mailer        helper.Mailer
	logger        *slog.Logger
}

func NewNotificationWorker(
	users UserContactFetcher,
	notifications repository.NotificationRepository,
	tx NotificationTxRunner,
	mailer helper.Mailer,
	logger *slog.Logger,
) *NotificationWorker {
	return &NotificationWorker{
		users: users, notifications: notifications,
		tx: tx, mailer: mailer, logger: logger,
	}
}

func (w *NotificationWorker) HandleSend(ctx context.Context, t *asynq.Task) error {
	var job model.NotificationJob
	if err := json.Unmarshal(t.Payload(), &job); err != nil {
		return fmt.Errorf("%w: payload task rusak: %v", asynq.SkipRetry, err)
	}

	if w.users == nil {
		return fmt.Errorf("%w: UserContactFetcher belum dikonfigurasi", asynq.SkipRetry)
	}

	var userID int
	var msg model.Message
	var err error

	switch job.EventType {
	case model.EventClaimApproved, model.EventClaimRejected, model.EventClaimWaitlisted, model.EventClaimPromoted:
		userID, msg, err = w.buildClaimMessage(ctx, job)
		if err != nil {
			return err
		}

	case model.EventCertificateIssued, model.EventCertificateRevoked:
		userID, msg, err = w.buildCertificateMessage(ctx, job)
		if err != nil {
			return err
		}

	default:
		return fmt.Errorf("%w: event_type tidak dikenal: %q", asynq.SkipRetry, job.EventType)
	}

	claimed := false
	err = w.tx.WithTxOnce(ctx, func(tx repository.DBTX) error {
		var err error
		claimed, err = w.notifications.WithTx(tx).Claim(ctx, model.Notification{
			OutboxID:  job.OutboxID,
			UserID:    userID,
			Channel:   "email",
			Subject:   msg.Subject,
			Body:      msg.Body,
		})
		return err
	})
	if err != nil {
		return err
	}

	if !claimed {
		alreadySent := true
		retry, _ := asynq.GetRetryCount(ctx)
		w.logger.Info("notification_processed",
			slog.Int64("outbox_id", job.OutboxID),
			slog.String("event", job.EventType),
			slog.Int("user_id", userID),
			slog.Int("retry", retry),
			slog.Bool("already_sent", alreadySent),
		)
		return nil
	}

	err = w.mailer.Send(ctx, msg)
	if errors.Is(err, helper.ErrPermanentDelivery) {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	if err != nil {
		return err
	}

	if err := w.notifications.MarkSent(ctx, job.OutboxID, userID); err != nil {
		return err
	}

	retry, _ := asynq.GetRetryCount(ctx)
	w.logger.Info("notification_processed",
		slog.Int64("outbox_id", job.OutboxID),
		slog.String("event", job.EventType),
		slog.Int("user_id", userID),
		slog.Int("retry", retry),
		slog.Bool("already_sent", false),
	)
	return nil
}

func (w *NotificationWorker) getContact(ctx context.Context, userID int) (string, string, error) {
	name, email, err := w.users.GetContact(ctx, userID)
	if errors.Is(err, repository.ErrNotFound) {
		return "", "", fmt.Errorf("%w: user %d tidak ditemukan", asynq.SkipRetry, userID)
	}
	if err != nil {
		return "", "", err
	}
	return name, email, nil
}

// buildClaimMessage parses a ClaimDecisionEvent payload and formats the email
// subject and body for claim lifecycle events.
func (w *NotificationWorker) buildClaimMessage(ctx context.Context, job model.NotificationJob) (int, model.Message, error) {
	var event model.ClaimDecisionEvent
	if err := json.Unmarshal(job.Payload, &event); err != nil {
		return 0, model.Message{}, fmt.Errorf("%w: payload claim rusak: %v", asynq.SkipRetry, err)
	}

	name, email, err := w.getContact(ctx, event.UserID)
	if err != nil {
		return 0, model.Message{}, err
	}

	subject, body := formatClaimEmail(job.EventType, name, event)
	return event.UserID, model.Message{
		To:      email,
		Subject: subject,
		Body:    body,
	}, nil
}

func formatClaimEmail(eventType, name string, event model.ClaimDecisionEvent) (string, string) {
	switch eventType {
	case model.EventClaimApproved:
		return "Klaim BANSOS Disetujui",
			fmt.Sprintf("Halo %s, klaim Anda untuk modul %s telah disetujui.", name, event.ModuleName)

	case model.EventClaimRejected:
		body := fmt.Sprintf("Halo %s, klaim Anda untuk modul %s ditolak.", name, event.ModuleName)
		if note := strings.TrimSpace(event.Note); note != "" {
			body += fmt.Sprintf(" Alasan: %s.", note)
		}
		return "Klaim BANSOS Ditolak", body

	case model.EventClaimWaitlisted:
		return "Anda Masuk Daftar Tunggu",
			fmt.Sprintf("Halo %s, kuota modul %s sudah penuh. Klaim Anda masuk daftar tunggu dan akan diproses otomatis bila ada slot kosong.", name, event.ModuleName)

	case model.EventClaimPromoted:
		return "Anda Mendapat Slot",
			fmt.Sprintf("Halo %s, ada slot kosong di modul %s. Klaim Anda sekarang menunggu verifikasi pengelola.", name, event.ModuleName)

	default:
		return "", ""
	}
}

// buildCertificateMessage parses a CertificateEvent payload and formats the
// email subject and body for certificate lifecycle events.
func (w *NotificationWorker) buildCertificateMessage(ctx context.Context, job model.NotificationJob) (int, model.Message, error) {
	var event model.CertificateEvent
	if err := json.Unmarshal(job.Payload, &event); err != nil {
		return 0, model.Message{}, fmt.Errorf("%w: payload certificate rusak: %v", asynq.SkipRetry, err)
	}

	name, email, err := w.getContact(ctx, event.UserID)
	if err != nil {
		return 0, model.Message{}, err
	}

	subject, body := formatCertificateEmail(job.EventType, name, event)
	return event.UserID, model.Message{
		To:      email,
		Subject: subject,
		Body:    body,
	}, nil
}

func formatCertificateEmail(eventType, name string, event model.CertificateEvent) (string, string) {
	switch eventType {
	case model.EventCertificateIssued:
		return "Sertifikat BANSOS Terbit",
			fmt.Sprintf("Selamat %s! Sertifikat untuk modul %s telah terbit dengan serial %s.", name, event.ModuleName, event.Serial)
	case model.EventCertificateRevoked:
		return "Sertifikat BANSOS Dicabut",
			fmt.Sprintf("Halo %s, sertifikat untuk modul %s dengan serial %s telah dicabut.", name, event.ModuleName, event.Serial)
	default:
		return "", ""
	}
}