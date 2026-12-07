package postgres

import (
	"context"
	"time"

	"github.com/lib/pq"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
)

// mergePostRow is the locked projection of a post involved in a merge.
type mergePostRow struct {
	ID         int         `db:"id"`
	Number     int         `db:"number"`
	Title      string      `db:"title"`
	Slug       string      `db:"slug"`
	Status     int         `db:"status"`
	OriginalID dbx.NullInt `db:"original_id"`
}

// mergePosts consolidates Source into Target in a single transaction.
// See cmd.MergePosts for the full set of invariants.
func mergePosts(ctx context.Context, c *cmd.MergePosts) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, actor *entity.User) error {
		actorID := 0
		if actor != nil {
			actorID = actor.ID
		}
		now := time.Now().UTC()

		// Lock both posts in id order so two concurrent merges can't deadlock.
		rows := []*mergePostRow{}
		if err := trx.Select(&rows, `
			SELECT id, number, title, slug, status, original_id
			FROM posts
			WHERE tenant_id = $1 AND id IN ($2, $3)
			ORDER BY id
			FOR UPDATE
		`, tenant.ID, c.Source.ID, c.Target.ID); err != nil {
			return errors.Wrap(err, "failed to lock posts for merge")
		}

		var sourceRow, targetRow *mergePostRow
		rowsByID := map[int]*mergePostRow{}
		for _, row := range rows {
			rowsByID[row.ID] = row
		}
		sourceRow = rowsByID[c.Source.ID]
		targetRow = rowsByID[c.Target.ID]
		if sourceRow == nil || targetRow == nil {
			return app.ErrNotFound
		}

		if sourceRow.ID == targetRow.ID {
			return app.ErrMergeSelf
		}

		if enum.PostStatus(sourceRow.Status) == enum.PostDeleted ||
			enum.PostStatus(targetRow.Status) == enum.PostDeleted {
			return app.ErrPostNotMergeable
		}

		// Reject repeated merges of the same source. The unique index on
		// post_merges(tenant_id, source_post_id) is the concurrency-safe backstop.
		alreadyMerged, err := trx.Exists(`
			SELECT 1 FROM post_merges
			WHERE tenant_id = $1 AND source_post_id = $2
		`, tenant.ID, sourceRow.ID)
		if err != nil {
			return errors.Wrap(err, "failed to check merge ledger")
		}
		if alreadyMerged {
			return app.ErrPostAlreadyMerged
		}

		// Reject reverse cycles: merging S into T adds the edge S -> T, so the
		// merge is cyclic if T can already reach S through original_id pointers.
		if err := ensureNoMergeCycle(trx, tenant.ID, targetRow, sourceRow.ID); err != nil {
			return err
		}

		// Record the merge first (before any content move). A concurrent merge
		// of the same source blocks on this unique key and then fails with
		// 23505, which we map to ErrPostAlreadyMerged.
		if _, err := trx.Execute(`
			INSERT INTO post_merges (tenant_id, source_post_id, target_post_id, merged_by_id, created_at)
			VALUES ($1, $2, $3, NULLIF($4, 0), $5)
		`, tenant.ID, sourceRow.ID, targetRow.ID, actorID, now); err != nil {
			if pqErr, ok := errors.Cause(err).(*pq.Error); ok && pqErr.Code == "23505" {
				return app.ErrPostAlreadyMerged
			}
			return errors.Wrap(err, "failed to record post merge")
		}

		// Move votes to the main post, keeping each voter's original vote time.
		// The post_votes primary key (user_id, post_id) plus ON CONFLICT DO
		// NOTHING makes a user who voted on both posts count exactly once.
		addedVotes, err := trx.Execute(`
			INSERT INTO post_votes (tenant_id, user_id, post_id, created_at)
			SELECT $1, user_id, $2, created_at
			FROM post_votes
			WHERE tenant_id = $1 AND post_id = $3
			ON CONFLICT DO NOTHING
		`, tenant.ID, targetRow.ID, sourceRow.ID)
		if err != nil {
			return errors.Wrap(err, "failed to merge votes into main post")
		}
		c.TargetVotesAdded = addedVotes

		// Remove the source vote rows so support is only counted on the main post.
		removedVotes, err := trx.Execute(`
			DELETE FROM post_votes
			WHERE tenant_id = $1 AND post_id = $2
		`, tenant.ID, sourceRow.ID)
		if err != nil {
			return errors.Wrap(err, "failed to remove votes from merged post")
		}
		c.SourceVotesRemoved = removedVotes

		// Move every comment (threads move together via parent_id) to the main
		// post, preserving author and created_at. Record the original post on
		// each comment so the discussion stays traceable to the old link.
		movedComments, err := trx.Execute(`
			UPDATE comments
			SET post_id = $2,
			    origin_post_id = COALESCE(origin_post_id, $3)
			WHERE tenant_id = $1 AND post_id = $3
		`, tenant.ID, targetRow.ID, sourceRow.ID)
		if err != nil {
			return errors.Wrap(err, "failed to move comments to main post")
		}
		c.CommentsMoved = movedComments

		// Comment attachments belong to the moved comments and must follow them;
		// post-level attachments (comment_id IS NULL) stay on the source post.
		if _, err := trx.Execute(`
			UPDATE attachments
			SET post_id = $2
			WHERE tenant_id = $1 AND post_id = $3 AND comment_id IS NOT NULL
		`, tenant.ID, targetRow.ID, sourceRow.ID); err != nil {
			return errors.Wrap(err, "failed to move comment attachments to main post")
		}

		// Mark the source as a duplicate of the main post. This is the same
		// pointer the duplicate UI and the old-link redirect use.
		if _, err := trx.Execute(`
			UPDATE posts
			SET status = $3,
			    original_id = $4,
			    response = '',
			    response_date = $5,
			    response_user_id = NULLIF($6, 0)
			WHERE id = $1 AND tenant_id = $2
		`, sourceRow.ID, tenant.ID, enum.PostDuplicate, targetRow.ID, now, actorID); err != nil {
			return errors.Wrap(err, "failed to mark merged post as duplicate")
		}

		// Reflect the new state on the command's entities for the caller/task.
		targetOriginal := &entity.OriginalPost{
			Number: targetRow.Number,
			Title:  targetRow.Title,
			Slug:   targetRow.Slug,
			Status: enum.PostOpen,
		}
		if c.Target != nil {
			targetOriginal.Status = c.Target.Status
		}
		c.Source.Status = enum.PostDuplicate
		c.Source.MergedInto = targetOriginal
		c.Source.Response = &entity.PostResponse{
			Text:        "",
			RespondedAt: now,
			User:        actor,
			Original:    targetOriginal,
		}
		if c.Target != nil {
			c.Target.MergedInto = nil
		}

		return nil
	})
}

// ensureNoMergeCycle walks the existing original_id chain starting at target
// and rejects the merge if it reaches source (which would close a cycle).
func ensureNoMergeCycle(trx *dbx.Trx, tenantID int, target *mergePostRow, sourceID int) error {
	visited := map[int]bool{target.ID: true}
	current := target.OriginalID
	for current.Valid {
		currentID := int(current.Int64)
		if currentID == sourceID {
			return app.ErrMergeCycle
		}
		if visited[currentID] {
			return app.ErrMergeCycle
		}
		visited[currentID] = true

		var next dbx.NullInt
		if err := trx.Scalar(&next, `
			SELECT original_id FROM posts WHERE tenant_id = $1 AND id = $2
		`, tenantID, currentID); err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				break
			}
			return errors.Wrap(err, "failed to walk post merge chain")
		}
		current = next
	}
	return nil
}
