package service_test

import (
	servicepkg "bansos-backend/app/service"
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"bansos-backend/app/repository"
)

type stubExpiryTxRunner struct{}

func (s *stubExpiryTxRunner) WithTxOnce(ctx context.Context, fn func(tx repository.DBTX) error) error {
	return fn(nil)
}

type stubExpiryRepo struct {
	findFn   func(ctx context.Context, db repository.DBTX) ([]int, error)
	expireFn func(ctx context.Context, db repository.DBTX, batchID int) (int64, error)
	closeFn  func(ctx context.Context, db repository.DBTX, batchID int) error
}

func (s *stubExpiryRepo) FindExpiredOpenBatches(ctx context.Context, db repository.DBTX) ([]int, error) {
	return s.findFn(ctx, db)
}

func (s *stubExpiryRepo) ExpireClaimsByBatch(ctx context.Context, db repository.DBTX, batchID int) (int64, error) {
	return s.expireFn(ctx, db, batchID)
}

func (s *stubExpiryRepo) CloseBatchAndReleaseSlots(ctx context.Context, db repository.DBTX, batchID int) error {
	return s.closeFn(ctx, db, batchID)
}

func TestExpiryWorker_HandleExpireBatch(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("sukses menutup batch kedaluwarsa dan melepas slot", func(t *testing.T) {
		var expiredBatches []int
		var closedBatches []int

		w := servicepkg.NewExpiryWorker(&stubExpiryTxRunner{}, &stubExpiryRepo{
			findFn: func(ctx context.Context, db repository.DBTX) ([]int, error) {
				return []int{10, 12}, nil
			},
			expireFn: func(ctx context.Context, db repository.DBTX, batchID int) (int64, error) {
				expiredBatches = append(expiredBatches, batchID)
				return 3, nil
			},
			closeFn: func(ctx context.Context, db repository.DBTX, batchID int) error {
				closedBatches = append(closedBatches, batchID)
				return nil
			},
		}, logger)

		if err := w.HandleExpireBatch(context.Background(), nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(expiredBatches) != 2 || len(closedBatches) != 2 {
			t.Fatalf("expected 2 batches diproses, got expired=%v closed=%v", expiredBatches, closedBatches)
		}
	})

	t.Run("error repository diteruskan untuk retry asynq", func(t *testing.T) {
		dbErr := errors.New("connection reset")
		w := servicepkg.NewExpiryWorker(&stubExpiryTxRunner{}, &stubExpiryRepo{
			findFn: func(ctx context.Context, db repository.DBTX) ([]int, error) {
				return nil, dbErr
			},
		}, logger)

		err := w.HandleExpireBatch(context.Background(), nil)
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected error %v, got %v", dbErr, err)
		}
	})

	t.Run("tidak ada batch kedaluwarsa, expire dan close tidak dipanggil", func(t *testing.T) {
		var expireCalled, closeCalled bool

		w := servicepkg.NewExpiryWorker(&stubExpiryTxRunner{}, &stubExpiryRepo{
			findFn: func(ctx context.Context, db repository.DBTX) ([]int, error) {
				return []int{}, nil
			},
			expireFn: func(ctx context.Context, db repository.DBTX, batchID int) (int64, error) {
				expireCalled = true
				return 0, nil
			},
			closeFn: func(ctx context.Context, db repository.DBTX, batchID int) error {
				closeCalled = true
				return nil
			},
		}, logger)

		if err := w.HandleExpireBatch(context.Background(), nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if expireCalled {
			t.Fatal("ExpireClaimsByBatch seharusnya tidak dipanggil saat tidak ada batch kedaluwarsa")
		}
		if closeCalled {
			t.Fatal("CloseBatchAndReleaseSlots seharusnya tidak dipanggil saat tidak ada batch kedaluwarsa")
		}
	})
}
