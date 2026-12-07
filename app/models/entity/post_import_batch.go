package entity

import "time"

// PostImportBatch is a staged CSV post-import preview. The unique
// (tenant_id, batch_key) constraint plus the file hash make confirm requests
// idempotent: retries with the same key and identical file content never
// create the posts twice.
type PostImportBatch struct {
	ID          int        `db:"id" json:"id"`
	TenantID    int        `db:"tenant_id" json:"tenantId"`
	BatchKey    string     `db:"batch_key" json:"batchKey"`
	FileHash    string     `db:"file_hash" json:"fileHash"`
	Status      string     `db:"status" json:"status"`
	TotalRows   int        `db:"total_rows" json:"totalRows"`
	CreatedBy   int        `db:"created_by" json:"createdBy"`
	CreatedAt   time.Time  `db:"created_at" json:"createdAt"`
	ConfirmedAt *time.Time `db:"confirmed_at" json:"confirmedAt,omitempty"`
}

// IsConfirmed reports whether the batch has already been confirmed.
func (b *PostImportBatch) IsConfirmed() bool {
	return b.Status == PostImportBatchStatusConfirmed
}

const (
	// PostImportBatchStatusPending is set when the preview is staged.
	PostImportBatchStatusPending = "pending"
	// PostImportBatchStatusConfirmed is set once a confirm request created the posts.
	PostImportBatchStatusConfirmed = "confirmed"
)
