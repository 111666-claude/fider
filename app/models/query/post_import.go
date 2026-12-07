package query

import "github.com/getfider/fider/app/models/entity"

// GetPostImportBatch returns the import batch stored for the current tenant
// with the given key, or app.ErrNotFound when there is none.
type GetPostImportBatch struct {
	BatchKey string

	Result *entity.PostImportBatch
}
