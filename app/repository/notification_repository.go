package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"bansos-backend/app/model"
)

type NotificationRepository interface {
	WithTx(tx DBTX) NotificationRepository
	Claim(ctx context.Context, n model.Notification) (bool, error)
	MarkSent(ctx context.Context, outboxID int64, userID int) error
	FindByUser(ctx context.Context, userID, limit int) ([]model.Notification, error)
}

type notificationRepository struct {
	db DBTX
}

func NewNotificationRepository(db DBTX) NotificationRepository {
	return &notificationRepository{db: db}
}

func (r *notificationRepository) WithTx(tx DBTX) NotificationRepository {
	return &notificationRepository{db: tx}
}

func (r *notificationRepository) Claim(ctx context.Context, n model.Notification) (bool, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO notifications (outbox_id, user_id, channel, subject, body)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (outbox_id, user_id) DO UPDATE
			SET subject = EXCLUDED.subject,
				body = EXCLUDED.body
			WHERE notifications.sent_at IS NULL
		RETURNING id`,
		n.OutboxID, n.UserID, n.Channel, n.Subject, n.Body).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("mencatat notifikasi: %w", err)
	}
	return true, nil
}

func (r *notificationRepository) MarkSent(ctx context.Context, outboxID int64, userID int) error {
	if _, err := r.db.Exec(ctx, `
		UPDATE notifications
		SET sent_at = NOW()
		WHERE outbox_id = $1 AND user_id = $2`,
		outboxID, userID); err != nil {
		return fmt.Errorf("menandai notifikasi terkirim: %w", err)
	}
	return nil
}

func (r *notificationRepository) FindByUser(ctx context.Context, userID, limit int) ([]model.Notification, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, outbox_id, user_id, channel, subject, body, sent_at
		FROM notifications
		WHERE user_id = $1
		ORDER BY outbox_id DESC
		LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("mengambil notifikasi: %w", err)
	}
	defer rows.Close()

	result := []model.Notification{}
	for rows.Next() {
		var n model.Notification
		if err := rows.Scan(&n.ID, &n.OutboxID, &n.UserID, &n.Channel, &n.Subject, &n.Body, &n.SentAt); err != nil {
			return nil, fmt.Errorf("membaca row notifikasi: %w", err)
		}
		result = append(result, n)
	}
	return result, rows.Err()
}