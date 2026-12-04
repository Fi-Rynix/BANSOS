package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/hibiken/asynq"

	"bansos-backend/app/repository"
)

const TaskExpireBatch = "batch:expire"

type ExpiryTxRunner interface {
	WithTxOnce(ctx context.Context, fn func(tx repository.DBTX) error) error
}

type ExpiryWorker struct {
	tx     ExpiryTxRunner
	repo   repository.ExpiryRepository
	logger *slog.Logger
}

func NewExpiryWorker(tx ExpiryTxRunner, repo repository.ExpiryRepository, logger *slog.Logger) *ExpiryWorker {
	return &ExpiryWorker{tx: tx, repo: repo, logger: logger}
}

func (w *ExpiryWorker) HandleExpireBatch(ctx context.Context, _ *asynq.Task) error {
	var totalBatches int
	var totalExpiredClaims int64

	err := w.tx.WithTxOnce(ctx, func(tx repository.DBTX) error {
		batchIDs, err := w.repo.FindExpiredOpenBatches(ctx, tx)
		if err != nil {
			return err
		}

		for _, id := range batchIDs {
			expiredCount, err := w.repo.ExpireClaimsByBatch(ctx, tx, id)
			if err != nil {
				return fmt.Errorf("expire claims batch %d: %w", id, err)
			}
			if err := w.repo.CloseBatchAndReleaseSlots(ctx, tx, id); err != nil {
				return fmt.Errorf("close batch %d: %w", id, err)
			}
			totalBatches++
			totalExpiredClaims += expiredCount
			if w.logger != nil {
				w.logger.Info("batch_expired",
					slog.Int("batch_id", id),
					slog.Int64("expired_claims", expiredCount),
				)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if totalBatches > 0 && w.logger != nil {
		w.logger.Info("expiry_job_done",
			slog.Int("total_batches", totalBatches),
			slog.Int64("total_expired_claims", totalExpiredClaims),
		)
	}
	return nil
}