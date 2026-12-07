package cmd

import "github.com/getfider/fider/app/models/entity"

// SavePostImportBatch persists a previewed import batch so a later confirm
// request can be matched to it by (tenant, batch key, file hash).
type SavePostImportBatch struct {
	Batch *entity.PostImportBatch
}

// MarkPostImportBatchConfirmed flips a pending batch to confirmed. The store
// must only update a row that is still pending so concurrent or retried
// confirm requests cannot create the posts twice.
type MarkPostImportBatchConfirmed struct {
	Batch *entity.PostImportBatch

	Result bool
}
