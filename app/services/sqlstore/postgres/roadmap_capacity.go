package postgres

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
)

// Roadmap stages are the post statuses rendered as columns on the Roadmap page
// (see enum.RoadmapStageStatuses). The store logic is generic over any post
// status; the service layer only exposes configuration for those stages.

type dbStageCapacity struct {
	ID        int             `db:"id"`
	TenantID  int             `db:"tenant_id"`
	Status    enum.PostStatus `db:"status"`
	Capacity  sql.NullInt64   `db:"capacity"`
	CreatedAt time.Time       `db:"created_at"`
	UpdatedAt time.Time       `db:"updated_at"`
	Occupied  int             `db:"occupied"`
	Waiting   int             `db:"waiting"`
}

type dbWaitlistEntry struct {
	ID         int             `db:"id"`
	TenantID   int             `db:"tenant_id"`
	PostID     int             `db:"post_id"`
	Stage      enum.PostStatus `db:"stage_status"`
	EnqueuedAt time.Time       `db:"enqueued_at"`
	PromotedAt sql.NullTime    `db:"promoted_at"`
}

type dbPostSummary struct {
	ID        int             `db:"id"`
	Number    int             `db:"number"`
	Title     string          `db:"title"`
	Slug      string          `db:"slug"`
	Status    enum.PostStatus `db:"status"`
	CreatedAt time.Time       `db:"created_at"`
}

// lockStageCapacities locks the capacity rows of the given stages (in ascending
// status order, so a transition that crosses two capped stages cannot deadlock
// with another transition crossing them in the opposite direction) and returns
// each stage's capacity. A nil value means the stage is unlimited (no row or a
// NULL capacity). The locks are held until the surrounding transaction commits.
func lockStageCapacities(trx *dbx.Trx, tenantID int, statuses ...enum.PostStatus) (map[enum.PostStatus]*int, error) {
	unique := make(map[enum.PostStatus]struct{}, len(statuses))
	for _, status := range statuses {
		unique[status] = struct{}{}
	}

	ordered := make([]enum.PostStatus, 0, len(unique))
	for status := range unique {
		ordered = append(ordered, status)
	}
	sort.Slice(ordered, func(i, j int) bool { return int(ordered[i]) < int(ordered[j]) })

	capacities := make(map[enum.PostStatus]*int, len(ordered))
	for _, status := range ordered {
		var capacity sql.NullInt64
		err := trx.Scalar(&capacity, `
			SELECT capacity
			FROM roadmap_stage_capacities
			WHERE tenant_id = $1 AND status = $2
			FOR UPDATE
		`, tenantID, int(status))
		if err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				capacities[status] = nil
				continue
			}
			return nil, errors.Wrap(err, "failed to lock roadmap stage capacity for status %d", int(status))
		}

		if capacity.Valid {
			value := int(capacity.Int64)
			capacities[status] = &value
		} else {
			capacities[status] = nil
		}
	}
	return capacities, nil
}

// countStageOccupants returns how many posts currently hold the given stage
// status. Every such post occupies one committed slot, including posts that
// were in the stage before a capacity was configured.
func countStageOccupants(trx *dbx.Trx, tenantID int, status enum.PostStatus) (int, error) {
	var count int
	if err := trx.Scalar(&count, `
		SELECT COUNT(*)
		FROM posts
		WHERE tenant_id = $1 AND status = $2
	`, tenantID, int(status)); err != nil {
		return 0, errors.Wrap(err, "failed to count occupants of roadmap stage %d", int(status))
	}
	return count, nil
}

// enqueuePostToWaitlist adds (or reactivates) the post's queue entry for the
// stage and returns its stable 1-based position among active entries, ordered
// by enqueued_at then id. An already-waiting post keeps its original enqueue
// time so retried status events do not move it backwards in the queue.
func enqueuePostToWaitlist(trx *dbx.Trx, tenantID, postID int, stage enum.PostStatus) (int, error) {
	_, err := trx.Execute(`
		INSERT INTO post_waitlist (tenant_id, post_id, stage_status, enqueued_at, promoted_at)
		VALUES ($1, $2, $3, NOW(), NULL)
		ON CONFLICT (tenant_id, post_id, stage_status) DO UPDATE
		SET promoted_at = NULL,
		    enqueued_at = CASE
		        WHEN post_waitlist.promoted_at IS NULL THEN post_waitlist.enqueued_at
		        ELSE EXCLUDED.enqueued_at
		    END
	`, tenantID, postID, int(stage))
	if err != nil {
		return 0, errors.Wrap(err, "failed to enqueue post %d on roadmap waitlist", postID)
	}

	var position int
	err = trx.Scalar(&position, `
		SELECT COUNT(*)
		FROM post_waitlist AS w
		WHERE w.tenant_id = $1
		  AND w.stage_status = $2
		  AND w.promoted_at IS NULL
		  AND (w.enqueued_at, w.id) <= (
		      SELECT q.enqueued_at, q.id
		      FROM post_waitlist AS q
		      WHERE q.tenant_id = $1 AND q.post_id = $3 AND q.stage_status = $2
		  )
	`, tenantID, int(stage), postID)
	if err != nil {
		return 0, errors.Wrap(err, "failed to calculate waitlist position for post %d", postID)
	}
	return position, nil
}

// closeWaitlistEntry marks a post's active queue entry as promoted without
// changing the post itself (used when a queued post is admitted directly).
func closeWaitlistEntry(trx *dbx.Trx, tenantID, postID int, stage enum.PostStatus) error {
	_, err := trx.Execute(`
		UPDATE post_waitlist
		SET promoted_at = NOW()
		WHERE tenant_id = $1 AND post_id = $2 AND stage_status = $3 AND promoted_at IS NULL
	`, tenantID, postID, int(stage))
	if err != nil {
		return errors.Wrap(err, "failed to close waitlist entry for post %d", postID)
	}
	return nil
}

// promoteWaitlistHead atomically admits the earliest active queue entry into
// the stage. It returns nil (without error) when the queue is empty or the
// head was already promoted by a competing event; the promoted_at guard makes
// duplicate status events unable to promote the same entry twice.
func promoteWaitlistHead(trx *dbx.Trx, tenantID int, stage enum.PostStatus) (*dbWaitlistEntry, error) {
	entry := &dbWaitlistEntry{}
	err := trx.Get(entry, `
		SELECT id, tenant_id, post_id, stage_status, enqueued_at, promoted_at
		FROM post_waitlist
		WHERE tenant_id = $1 AND stage_status = $2 AND promoted_at IS NULL
		ORDER BY enqueued_at ASC, id ASC
		LIMIT 1
		FOR UPDATE
	`, tenantID, int(stage))
	if err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to select head of roadmap waitlist for stage %d", int(stage))
	}

	rows, err := trx.Execute(`
		UPDATE post_waitlist
		SET promoted_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND promoted_at IS NULL
	`, entry.ID, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to mark waitlist entry %d as promoted", entry.ID)
	}
	if rows != 1 {
		// Defensive: the entry was consumed by another promotion; the caller's
		// capacity loop will re-evaluate and pick the next head.
		return nil, nil
	}

	if _, err := trx.Execute(`
		UPDATE posts
		SET status = $3
		WHERE id = $1 AND tenant_id = $2
	`, entry.PostID, tenantID, int(stage)); err != nil {
		return nil, errors.Wrap(err, "failed to promote waitlisted post %d into stage %d", entry.PostID, int(stage))
	}

	entry.PromotedAt = sql.NullTime{Time: time.Now(), Valid: true}
	return entry, nil
}

// fillStageToCapacity promotes queue heads until the stage has capacity
// occupants or the queue is empty. The caller must hold the stage capacity
// row lock (see lockStageCapacities / the capacity upsert). It returns the
// post IDs that were promoted, in FIFO order.
func fillStageToCapacity(trx *dbx.Trx, tenantID int, stage enum.PostStatus, capacity int) ([]int, error) {
	promotedPostIDs := make([]int, 0)
	for {
		occupied, err := countStageOccupants(trx, tenantID, stage)
		if err != nil {
			return nil, err
		}
		if occupied >= capacity {
			break
		}

		entry, err := promoteWaitlistHead(trx, tenantID, stage)
		if err != nil {
			return nil, err
		}
		if entry == nil {
			break
		}
		promotedPostIDs = append(promotedPostIDs, entry.PostID)
	}
	return promotedPostIDs, nil
}

// loadStageCapacity reads a single capacity row with its aggregate counts.
func loadStageCapacity(trx *dbx.Trx, tenantID int, stage enum.PostStatus) (*entity.RoadmapStageCapacity, error) {
	row := &dbStageCapacity{}
	err := trx.Get(row, `
		SELECT c.id, c.tenant_id, c.status, c.capacity, c.created_at, c.updated_at,
		       (SELECT COUNT(*) FROM posts p
		         WHERE p.tenant_id = c.tenant_id AND p.status = c.status) AS occupied,
		       (SELECT COUNT(*) FROM post_waitlist w
		         WHERE w.tenant_id = c.tenant_id AND w.stage_status = c.status
		           AND w.promoted_at IS NULL) AS waiting
		FROM roadmap_stage_capacities c
		WHERE c.tenant_id = $1 AND c.status = $2
	`, tenantID, int(stage))
	if err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to load roadmap stage capacity")
	}

	result := &entity.RoadmapStageCapacity{
		ID:        row.ID,
		TenantID:  row.TenantID,
		Status:    row.Status,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
		Occupied:  row.Occupied,
		Waiting:   row.Waiting,
	}
	if row.Capacity.Valid {
		capacity := int(row.Capacity.Int64)
		result.Capacity = &capacity
	}
	return result, nil
}

func setRoadmapStageCapacity(ctx context.Context, c *cmd.SetRoadmapStageCapacity) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if !c.Status.IsRoadmapStage() {
			return errors.New("roadmap capacity can only be configured for planned, started or completed stages")
		}
		if c.Capacity != nil && *c.Capacity < 0 {
			return errors.New("roadmap stage capacity must be zero or a positive number")
		}

		if c.Capacity == nil {
			// Removing the cap returns the stage to unlimited behavior; drain the
			// waitlist in FIFO order so no queued feedback is left behind.
			if _, err := trx.Execute(`
				DELETE FROM roadmap_stage_capacities
				WHERE tenant_id = $1 AND status = $2
			`, tenant.ID, int(c.Status)); err != nil {
				return errors.Wrap(err, "failed to remove roadmap stage capacity")
			}
			for {
				entry, err := promoteWaitlistHead(trx, tenant.ID, c.Status)
				if err != nil {
					return err
				}
				if entry == nil {
					break
				}
			}
		} else {
			capacity := *c.Capacity
			// The upsert's row lock serializes this configuration change with the
			// per-stage locks taken by status transitions.
			if _, err := trx.Execute(`
				INSERT INTO roadmap_stage_capacities (tenant_id, status, capacity, created_at, updated_at)
				VALUES ($1, $2, $3, NOW(), NOW())
				ON CONFLICT (tenant_id, status) DO UPDATE
				SET capacity = EXCLUDED.capacity,
				    updated_at = NOW()
			`, tenant.ID, int(c.Status), capacity); err != nil {
				return errors.Wrap(err, "failed to set roadmap stage capacity")
			}

			// A new or raised capacity can immediately free slots for the queue.
			if _, err := fillStageToCapacity(trx, tenant.ID, c.Status, capacity); err != nil {
				return err
			}
		}

		result, err := loadStageCapacity(trx, tenant.ID, c.Status)
		if err != nil {
			return err
		}
		c.Result = result
		return nil
	})
}

func getRoadmapStageCapacities(ctx context.Context, q *query.GetRoadmapStageCapacities) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		rows := make([]*dbStageCapacity, 0)
		err := trx.Select(&rows, `
			SELECT c.id, c.tenant_id, c.status, c.capacity, c.created_at, c.updated_at,
			       (SELECT COUNT(*) FROM posts p
			         WHERE p.tenant_id = c.tenant_id AND p.status = c.status) AS occupied,
			       (SELECT COUNT(*) FROM post_waitlist w
			         WHERE w.tenant_id = c.tenant_id AND w.stage_status = c.status
			           AND w.promoted_at IS NULL) AS waiting
			FROM roadmap_stage_capacities c
			WHERE c.tenant_id = $1
			ORDER BY c.status
		`, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to list roadmap stage capacities")
		}

		q.Result = make([]*entity.RoadmapStageCapacity, 0, len(rows))
		for _, row := range rows {
			item := &entity.RoadmapStageCapacity{
				ID:        row.ID,
				TenantID:  row.TenantID,
				Status:    row.Status,
				CreatedAt: row.CreatedAt,
				UpdatedAt: row.UpdatedAt,
				Occupied:  row.Occupied,
				Waiting:   row.Waiting,
			}
			if row.Capacity.Valid {
				capacity := int(row.Capacity.Int64)
				item.Capacity = &capacity
			}
			q.Result = append(q.Result, item)
		}
		return nil
	})
}

func getRoadmapWaitlist(ctx context.Context, q *query.GetRoadmapWaitlist) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if !q.Status.IsRoadmapStage() {
			return errors.New("roadmap waitlist is only available for planned, started or completed stages")
		}

		rows := make([]*dbWaitlistEntry, 0)
		err := trx.Select(&rows, `
			SELECT id, tenant_id, post_id, stage_status, enqueued_at, promoted_at
			FROM post_waitlist
			WHERE tenant_id = $1 AND stage_status = $2 AND promoted_at IS NULL
			ORDER BY enqueued_at ASC, id ASC
		`, tenant.ID, int(q.Status))
		if err != nil {
			return errors.Wrap(err, "failed to get roadmap waitlist")
		}

		postsByID := make(map[int]*entity.Post, len(rows))
		if len(rows) > 0 {
			postIDs := make([]int, 0, len(rows))
			for _, row := range rows {
				postIDs = append(postIDs, row.PostID)
			}

			summaries := make([]*dbPostSummary, 0)
			if err := trx.Select(&summaries, `
				SELECT id, number, title, slug, status, created_at
				FROM posts
				WHERE tenant_id = $1 AND id = ANY($2)
			`, tenant.ID, postIDs); err != nil {
				return errors.Wrap(err, "failed to load waitlist posts")
			}
			for _, summary := range summaries {
				postsByID[summary.ID] = &entity.Post{
					ID:        summary.ID,
					Number:    summary.Number,
					Title:     summary.Title,
					Slug:      summary.Slug,
					Status:    summary.Status,
					CreatedAt: summary.CreatedAt,
				}
			}
		}

		q.Result = make([]*entity.PostWaitlistEntry, 0, len(rows))
		for position, row := range rows {
			entry := &entity.PostWaitlistEntry{
				ID:         row.ID,
				TenantID:   row.TenantID,
				PostID:     row.PostID,
				Stage:      row.Stage,
				EnqueuedAt: row.EnqueuedAt,
				Position:   position + 1,
				Post:       postsByID[row.PostID],
			}
			if row.PromotedAt.Valid {
				promotedAt := row.PromotedAt.Time
				entry.PromotedAt = &promotedAt
			}
			q.Result = append(q.Result, entry)
		}
		return nil
	})
}
