package postgres

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
)

func savePostImportBatch(ctx context.Context, c *cmd.SavePostImportBatch) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		batch := c.Batch
		batch.TenantID = tenant.ID
		batch.CreatedBy = user.ID

		err := trx.Get(&batch.ID, `
			INSERT INTO post_import_batches (tenant_id, batch_key, file_hash, status, total_rows, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, tenant.ID, batch.BatchKey, batch.FileHash, batch.Status, batch.TotalRows, user.ID, time.Now())
		if err != nil {
			return errors.Wrap(err, "failed to save post import batch")
		}
		return nil
	})
}

func getPostImportBatch(ctx context.Context, q *query.GetPostImportBatch) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		row := struct {
			ID          int          `db:"id"`
			TenantID    int          `db:"tenant_id"`
			BatchKey    string       `db:"batch_key"`
			FileHash    string       `db:"file_hash"`
			Status      string       `db:"status"`
			TotalRows   int          `db:"total_rows"`
			CreatedBy   int          `db:"created_by"`
			CreatedAt   time.Time    `db:"created_at"`
			ConfirmedAt dbx.NullTime `db:"confirmed_at"`
		}{}
		err := trx.Get(&row, `
			SELECT id, tenant_id, batch_key, file_hash, status, total_rows, created_by, created_at, confirmed_at
			FROM post_import_batches
			WHERE tenant_id = $1 AND batch_key = $2
		`, tenant.ID, q.BatchKey)
		if err != nil {
			return errors.Wrap(err, "failed to get post import batch with key '%s'", q.BatchKey)
		}
		batch := &entity.PostImportBatch{
			ID:        row.ID,
			TenantID:  row.TenantID,
			BatchKey:  row.BatchKey,
			FileHash:  row.FileHash,
			Status:    row.Status,
			TotalRows: row.TotalRows,
			CreatedBy: row.CreatedBy,
			CreatedAt: row.CreatedAt,
		}
		if row.ConfirmedAt.Valid {
			confirmedAt := row.ConfirmedAt.Time
			batch.ConfirmedAt = &confirmedAt
		}
		q.Result = batch
		return nil
	})
}

func markPostImportBatchConfirmed(ctx context.Context, c *cmd.MarkPostImportBatchConfirmed) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		affected, err := trx.Execute(`
			UPDATE post_import_batches
			SET status = $3, confirmed_at = $4
			WHERE tenant_id = $1 AND batch_key = $2 AND status = $5
		`, tenant.ID, c.Batch.BatchKey, entity.PostImportBatchStatusConfirmed, time.Now(), entity.PostImportBatchStatusPending)
		if err != nil {
			return errors.Wrap(err, "failed to confirm post import batch")
		}
		c.Result = affected > 0
		if c.Result {
			c.Batch.Status = entity.PostImportBatchStatusConfirmed
			now := time.Now()
			c.Batch.ConfirmedAt = &now
		}
		return nil
	})
}
