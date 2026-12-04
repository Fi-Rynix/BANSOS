package repository

import (
	"context"
	"fmt"
)

type ExpiryRepository interface {
	FindExpiredOpenBatches(ctx context.Context, db DBTX) ([]int, error)
	ExpireClaimsByBatch(ctx context.Context, db DBTX, batchID int) (int64, error)
	CloseBatchAndReleaseSlots(ctx context.Context, db DBTX, batchID int) error
}

type expiryRepository struct{}

func NewExpiryRepository() ExpiryRepository {
	return &expiryRepository{}
}

func (r *expiryRepository) FindExpiredOpenBatches(ctx context.Context, db DBTX) ([]int, error) {
	rows, err := db.Query(ctx, `
		SELECT id
		FROM batches
		WHERE status = 'open' AND closes_at <= NOW()
		FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return nil, fmt.Errorf("query expired batches: %w", err)
	}
	defer rows.Close()

	ids := make([]int, 0)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *expiryRepository) ExpireClaimsByBatch(ctx context.Context, db DBTX, batchID int) (int64, error) {
	tag, err := db.Exec(ctx, `
		UPDATE claims
		SET status = 'expired'
		WHERE batch_id = $1 AND status IN ('pending', 'waitlisted')`, batchID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *expiryRepository) CloseBatchAndReleaseSlots(ctx context.Context, db DBTX, batchID int) error {
	_, err := db.Exec(ctx, `
		UPDATE batches
		SET status = 'closed',
		    allocated = (
		        SELECT COUNT(*)
		        FROM claims
		        WHERE batch_id = $1 AND status = 'approved'
		    )
		WHERE id = $1`, batchID)
	return err
}