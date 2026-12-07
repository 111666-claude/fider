package postgres

import (
	"context"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
)

// newPostVersionConflict loads the current post and builds the typed conflict
// returned when a conditional write's expected revision no longer matches.
// A post that disappeared surfaces app.ErrNotFound instead.
func newPostVersionConflict(ctx context.Context, postID, expectedVersion int) error {
	q := &query.GetPostByID{PostID: postID}
	if err := getPostByID(ctx, q); err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return app.ErrNotFound
		}
		return err
	}

	return entity.NewVersionConflict(q.Result, expectedVersion)
}

// bumpPostVersion advances the post aggregate revision after a secondary
// mutation (tag assignment/removal) that does not itself UPDATE the posts row.
// When expected is non-nil the increment is conditional on the stored version
// and a mismatch produces a *entity.VersionConflictError carrying the current
// post. When expected is nil the bump is unconditional (legacy clients).
func bumpPostVersion(ctx context.Context, trx *dbx.Trx, tenantID, postID int, expected *int) error {
	if expected == nil {
		if _, err := trx.Execute(
			`UPDATE posts SET version = version + 1 WHERE id = $1 AND tenant_id = $2`,
			postID, tenantID,
		); err != nil {
			return errors.Wrap(err, "failed to bump post version")
		}
		return nil
	}

	rows, err := trx.Execute(
		`UPDATE posts SET version = version + 1 WHERE id = $1 AND tenant_id = $2 AND version = $3`,
		postID, tenantID, *expected,
	)
	if err != nil {
		return errors.Wrap(err, "failed to conditionally bump post version")
	}
	if rows == 0 {
		return newPostVersionConflict(ctx, postID, *expected)
	}
	return nil
}
