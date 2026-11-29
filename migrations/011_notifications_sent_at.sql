ALTER TABLE notifications
    ALTER COLUMN sent_at DROP NOT NULL,
    ALTER COLUMN sent_at DROP DEFAULT;

CREATE INDEX IF NOT EXISTS notifications_pending_idx
    ON notifications (outbox_id)
    WHERE sent_at IS NULL;
