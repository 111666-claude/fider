package postgres

import (
	"context"
	"database/sql"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/clock"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
)

const scheduledPostStatusColumns = `
	id, tenant_id, post_id, target_status, snapshot_status, response_text, execute_at,
	requested_by, status, conflict_status, processed_at, error_message,
	created_at, updated_at
`

// scheduledPostStatusRow is the direct DB representation of a post_status_schedules row.
type scheduledPostStatusRow struct {
	ID             int            `db:"id"`
	TenantID       int            `db:"tenant_id"`
	PostID         int            `db:"post_id"`
	TargetStatus   int            `db:"target_status"`
	SnapshotStatus int            `db:"snapshot_status"`
	ResponseText   string         `db:"response_text"`
	ExecuteAt      time.Time      `db:"execute_at"`
	RequestedBy    int            `db:"requested_by"`
	Status         string         `db:"status"`
	ConflictStatus sql.NullInt64  `db:"conflict_status"`
	ProcessedAt    dbx.NullTime   `db:"processed_at"`
	ErrorMessage   dbx.NullString `db:"error_message"`
	CreatedAt      time.Time      `db:"created_at"`
	UpdatedAt      time.Time      `db:"updated_at"`
}

func (row scheduledPostStatusRow) toModel() *entity.ScheduledPostStatus {
	schedule := &entity.ScheduledPostStatus{
		ID:             row.ID,
		TenantID:       row.TenantID,
		PostID:         row.PostID,
		TargetStatus:   row.TargetStatus,
		SnapshotStatus: row.SnapshotStatus,
		ResponseText:   row.ResponseText,
		ExecuteAt:      row.ExecuteAt,
		RequestedBy:    row.RequestedBy,
		Status:         row.Status,
		ErrorMessage:   row.ErrorMessage.String,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
	if row.ConflictStatus.Valid {
		v := int(row.ConflictStatus.Int64)
		schedule.ConflictStatus = &v
	}
	if row.ProcessedAt.Valid {
		t := row.ProcessedAt.Time
		schedule.ProcessedAt = &t
	}
	return schedule
}

func scanScheduledPostStatus(trx *dbx.Trx, query string, args ...any) (*entity.ScheduledPostStatus, error) {
	row := scheduledPostStatusRow{}
	if err := trx.Get(&row, query, args...); err != nil {
		return nil, err
	}
	return row.toModel(), nil
}

func schedulePostStatusChange(ctx context.Context, c *cmd.SchedulePostStatusChange) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		existing := &query.GetPendingScheduledPostStatus{PostID: c.Post.ID, TenantID: tenant.ID}
		if err := getPendingScheduledPostStatus(ctx, existing); err != nil && errors.Cause(err) != app.ErrNotFound {
			return err
		}
		if existing.Result != nil {
			return errors.Wrap(app.ErrConflict, "post '%d' already has a pending scheduled status change", c.Post.ID)
		}

		return insertScheduledPostStatus(trx, tenant, c.Post, c.TargetStatus, c.ResponseText, c.ExecuteAt, c.RequestedBy.ID, &c.Result)
	})
}

func replaceScheduledPostStatusChange(ctx context.Context, c *cmd.ReplaceScheduledPostStatusChange) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		// Cancel any current pending schedule first; the partial unique index then lets the
		// new row in. Both statements share this transaction, so readers never see zero timers.
		if _, err := trx.Execute(`
			UPDATE post_status_schedules
			SET status = $3, processed_at = now(), updated_at = now()
			WHERE post_id = $1 AND tenant_id = $2 AND status = $4
		`, c.Post.ID, tenant.ID, entity.ScheduleCancelled, entity.SchedulePending); err != nil {
			return errors.Wrap(err, "failed to cancel previous scheduled status change")
		}

		return insertScheduledPostStatus(trx, tenant, c.Post, c.TargetStatus, c.ResponseText, c.ExecuteAt, c.RequestedBy.ID, &c.Result)
	})
}

func insertScheduledPostStatus(trx *dbx.Trx, tenant *entity.Tenant, post *entity.Post,
	target enum.PostStatus, text string, executeAt time.Time, requestedByUserID int, out **entity.ScheduledPostStatus) error {

	var id int
	err := trx.Get(&id, `
		INSERT INTO post_status_schedules
			(tenant_id, post_id, target_status, snapshot_status, response_text, execute_at, requested_by, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id
	`, tenant.ID, post.ID, target, int(post.Status), text, executeAt, requestedByUserID, entity.SchedulePending)
	if err != nil {
		return errors.Wrap(err, "failed to insert scheduled post status change")
	}

	schedule, err := scanScheduledPostStatus(trx,
		"SELECT "+scheduledPostStatusColumns+" FROM post_status_schedules WHERE id = $1 AND tenant_id = $2",
		id, tenant.ID)
	if err != nil {
		return errors.Wrap(err, "failed to load inserted scheduled post status change")
	}
	*out = schedule
	return nil
}

func cancelScheduledPostStatus(ctx context.Context, c *cmd.CancelScheduledPostStatus) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		result, err := trx.Execute(`
			UPDATE post_status_schedules
			SET status = $3, processed_at = now(), updated_at = now()
			WHERE id = $1 AND tenant_id = $2 AND status = $4
		`, c.ScheduleID, tenant.ID, entity.ScheduleCancelled, entity.SchedulePending)
		if err != nil {
			return errors.Wrap(err, "failed to cancel scheduled post status change")
		}
		if result == 0 {
			return errors.Wrap(app.ErrNotFound, "pending scheduled status change '%d' not found", c.ScheduleID)
		}
		return nil
	})
}

func markScheduledPostStatusTerminal(ctx context.Context, c *cmd.MarkScheduledPostStatusTerminal) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		// Only a still-pending row can transition. This is the idempotency guard:
		// once a run has claimed/finished the schedule, every later run affects zero rows.
		result, err := trx.Execute(`
			UPDATE post_status_schedules
			SET status = $3, conflict_status = $4, error_message = $5,
			    processed_at = now(), updated_at = now()
			WHERE id = $1 AND tenant_id = $2 AND status = $6
		`, c.ScheduleID, c.TenantID, c.Status, c.ConflictStatus, c.ErrorMessage, entity.SchedulePending)
		if err != nil {
			return errors.Wrap(err, "failed to mark scheduled post status change as '%s'", c.Status)
		}
		if result == 0 {
			return errors.Wrap(app.ErrNotFound, "pending scheduled status change '%d' not found", c.ScheduleID)
		}
		return nil
	})
}

func getPendingScheduledPostStatus(ctx context.Context, q *query.GetPendingScheduledPostStatus) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		schedule, err := scanScheduledPostStatus(trx, `
			SELECT `+scheduledPostStatusColumns+`
			FROM post_status_schedules
			WHERE post_id = $1 AND tenant_id = $2 AND status = $3
		`, q.PostID, q.TenantID, entity.SchedulePending)
		if err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				return app.ErrNotFound
			}
			return errors.Wrap(err, "failed to get pending scheduled status change for post '%d'", q.PostID)
		}
		q.Result = schedule
		return nil
	})
}

func getScheduledPostStatusByID(ctx context.Context, q *query.GetScheduledPostStatusByID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		schedule, err := scanScheduledPostStatus(trx, `
			SELECT `+scheduledPostStatusColumns+`
			FROM post_status_schedules
			WHERE id = $1 AND tenant_id = $2
		`, q.ScheduleID, q.TenantID)
		if err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				return app.ErrNotFound
			}
			return errors.Wrap(err, "failed to get scheduled status change '%d'", q.ScheduleID)
		}
		q.Result = schedule
		return nil
	})
}

func getDueScheduledPostStatuses(ctx context.Context, q *query.GetDueScheduledPostStatuses) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		limit := q.Limit
		if limit <= 0 {
			limit = 100
		}
		var due []*query.DueScheduledPostStatus
		// The current time is passed from the shared clock rather than read inside the
		// database, so a frozen clock in tests makes due selection fully deterministic.
		err := trx.Select(&due, `
			SELECT id, tenant_id, post_id, execute_at
			FROM post_status_schedules
			WHERE status = $1 AND execute_at <= $3
			ORDER BY execute_at ASC, id ASC
			LIMIT $2
		`, entity.SchedulePending, limit, clock.Now())
		if err != nil {
			return errors.Wrap(err, "failed to get due scheduled post status changes")
		}
		q.Result = due
		return nil
	})
}

// scheduledPostStatusListRow is the flat row shape for list queries (dbx.Select
// requires a slice of pointers to a named struct type).
type scheduledPostStatusListRow struct {
	ID             int            `db:"id"`
	TenantID       int            `db:"tenant_id"`
	PostID         int            `db:"post_id"`
	TargetStatus   int            `db:"target_status"`
	SnapshotStatus int            `db:"snapshot_status"`
	ResponseText   string         `db:"response_text"`
	ExecuteAt      time.Time      `db:"execute_at"`
	RequestedBy    int            `db:"requested_by"`
	Status         string         `db:"status"`
	ConflictStatus sql.NullInt64  `db:"conflict_status"`
	ProcessedAt    dbx.NullTime   `db:"processed_at"`
	ErrorMessage   dbx.NullString `db:"error_message"`
	CreatedAt      time.Time      `db:"created_at"`
	UpdatedAt      time.Time      `db:"updated_at"`
	PostNumber     sql.NullInt64  `db:"post_number"`
	PostTitle      sql.NullString `db:"post_title"`
	PostSlug       sql.NullString `db:"post_slug"`
}

func listScheduledPostStatuses(ctx context.Context, q *query.ListScheduledPostStatuses) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		var rows []*scheduledPostStatusListRow

		querySQL := `
			SELECT s.id, s.tenant_id, s.post_id, s.target_status, s.snapshot_status, s.response_text,
			       s.execute_at, s.requested_by, s.status, s.conflict_status, s.processed_at,
			       s.error_message, s.created_at, s.updated_at,
			       p.number AS post_number, p.title AS post_title, p.slug AS post_slug
			FROM post_status_schedules s
			INNER JOIN posts p ON p.id = s.post_id AND p.tenant_id = s.tenant_id
			WHERE s.tenant_id = $1
		`
		args := []any{q.TenantID}
		if q.PostID > 0 {
			querySQL += ` AND s.post_id = $2`
			args = append(args, q.PostID)
		}
		// Pending first (soonest execute_at), then every terminal row newest-first.
		querySQL += ` ORDER BY (s.status <> 'pending'), s.execute_at ASC, s.id DESC`

		if err := trx.Select(&rows, querySQL, args...); err != nil {
			return errors.Wrap(err, "failed to list scheduled post status changes")
		}

		q.Result = make([]*entity.ScheduledPostStatus, 0, len(rows))
		for _, row := range rows {
			schedule := scheduledPostStatusRow{
				ID:             row.ID,
				TenantID:       row.TenantID,
				PostID:         row.PostID,
				TargetStatus:   row.TargetStatus,
				SnapshotStatus: row.SnapshotStatus,
				ResponseText:   row.ResponseText,
				ExecuteAt:      row.ExecuteAt,
				RequestedBy:    row.RequestedBy,
				Status:         row.Status,
				ConflictStatus: row.ConflictStatus,
				ProcessedAt:    row.ProcessedAt,
				ErrorMessage:   row.ErrorMessage,
				CreatedAt:      row.CreatedAt,
				UpdatedAt:      row.UpdatedAt,
			}.toModel()
			if row.PostNumber.Valid {
				schedule.PostNumber = int(row.PostNumber.Int64)
				schedule.PostTitle = row.PostTitle.String
				schedule.PostSlug = row.PostSlug.String
			}
			q.Result = append(q.Result, schedule)
		}
		return nil
	})
}

// executeDueScheduledPostStatus runs one due schedule on the caller's transaction.
// The whole flow (claim → re-validate → conflict check → apply → mark terminal)
// happens on one connection so the row lock and status transition are atomic.
func executeDueScheduledPostStatus(ctx context.Context, c *cmd.ExecuteDueScheduledPostStatus) error {
	return using(ctx, func(trx *dbx.Trx, _ *entity.Tenant, _ *entity.User) error {
		return runDueScheduleOnTrx(ctx, trx, c.ScheduleID, c.TenantID, c.PostID, &c.Applied, &c.Post, &c.PrevStatus, &c.Operator)
	})
}

// runDueScheduledPostStatusInTx executes one due schedule in a fresh, dedicated
// transaction that commits or rolls back independently of the job's outer transaction.
// This keeps a single bad schedule from poisoning every other due row in the same tick.
func runDueScheduledPostStatusInTx(ctx context.Context, c *cmd.RunDueScheduledPostStatusInTx) error {
	trx, err := dbx.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to begin transaction for scheduled status change '%d'", c.ScheduleID)
	}

	txCtx := context.WithValue(ctx, app.TransactionCtxKey, trx)
	execErr := runDueScheduleOnTrx(txCtx, trx, c.ScheduleID, c.TenantID, c.PostID, &c.Applied, &c.Post, &c.PrevStatus, &c.Operator)
	if execErr != nil {
		trx.MustRollback()
		return execErr
	}
	if err := trx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit scheduled status change '%d'", c.ScheduleID)
	}
	return nil
}

// runDueScheduleOnTrx contains the guarded execution of one schedule against a given
// transaction. Outputs are written through pointers so both the plain and transactional
// command wrappers share exactly this implementation.
func runDueScheduleOnTrx(ctx context.Context, trx *dbx.Trx, scheduleID, tenantID, postID int,
	applied *bool, outPost **entity.Post, prevStatus *enum.PostStatus, outOperator **entity.User) error {

	// 1. Atomically claim the row. FOR UPDATE serialises duplicate runs; the status
	//    filter means a second run sees no row once the first has committed, so the
	//    status change and its notification can never happen twice.
	row := scheduledPostStatusRow{}
	err := trx.Get(&row, `
		SELECT `+scheduledPostStatusColumns+`
		FROM post_status_schedules
		WHERE id = $1 AND tenant_id = $2 AND status = $3
		FOR UPDATE
	`, scheduleID, tenantID, entity.SchedulePending)
	if err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			// Already processed by another run (duplicate scheduling or process restart):
			// nothing to do, and crucially no second notification.
			return nil
		}
		return errors.Wrap(err, "failed to claim scheduled status change '%d'", scheduleID)
	}

	// Defence in depth: even if a caller bypasses the due-query, an executor must never
	// apply a change before its scheduled time. Leave the row pending for a later tick.
	if row.ExecuteAt.After(clock.Now()) {
		return nil
	}

	tenant, err := getTenantByIDForSchedule(trx, row.TenantID)
	if err != nil {
		return failSchedule(trx, scheduleID, tenantID, "tenant no longer exists")
	}
	if tenant.IsDisabled() {
		return failSchedule(trx, scheduleID, tenantID, "tenant is disabled")
	}

	// 2. Re-validate the post under the tenant scope.
	tenantCtx := context.WithValue(ctx, app.TenantCtxKey, tenant)
	postQ := &query.GetPostByID{PostID: row.PostID}
	if err := getPostByID(tenantCtx, postQ); err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return failSchedule(trx, scheduleID, tenantID, "post no longer exists")
		}
		return err
	}
	post := postQ.Result

	// 3. Re-validate the operator: they must still exist and still be staff on the tenant.
	operatorQ := &query.GetUserByID{UserID: row.RequestedBy, TenantID: tenant.ID}
	if err := getUserByID(tenantCtx, operatorQ); err != nil {
		return failSchedule(trx, scheduleID, tenantID, "operator no longer exists")
	}
	operator := operatorQ.Result
	if !operator.IsCollaborator() {
		return failSchedule(trx, scheduleID, tenantID, "operator lost staff permissions")
	}

	// 4. Conflict detection: a manual change moved the post since scheduling. Never
	//    overwrite it — record the actual current status and leave the post untouched.
	if int(post.Status) != row.SnapshotStatus {
		currentStatus := int(post.Status)
		return markTerminal(trx, &cmd.MarkScheduledPostStatusTerminal{
			ScheduleID:     scheduleID,
			TenantID:       tenantID,
			Status:         entity.ScheduleConflict,
			ConflictStatus: &currentStatus,
		})
	}

	prev := post.Status
	target := enum.PostStatus(row.TargetStatus)

	// 5. Apply the change as the original operator, on the tenant scope, reusing the
	//    exact same command path as an immediate staff status change.
	applyCtx := context.WithValue(tenantCtx, app.UserCtxKey, operator)
	applyCtx = context.WithValue(applyCtx, app.TransactionCtxKey, trx)
	if err := bus.Dispatch(applyCtx, &cmd.SetPostResponse{
		Post:   post,
		Text:   row.ResponseText,
		Status: target,
	}); err != nil {
		return failSchedule(trx, scheduleID, tenantID, err.Error())
	}

	// 6. Mark completed before returning; the job only enqueues a notification when applied.
	if err := markTerminal(trx, &cmd.MarkScheduledPostStatusTerminal{
		ScheduleID: scheduleID,
		TenantID:   tenantID,
		Status:     entity.ScheduleCompleted,
	}); err != nil {
		return err
	}

	*applied = true
	*outPost = post
	*outOperator = operator
	*prevStatus = prev
	return nil
}

func markTerminal(trx *dbx.Trx, c *cmd.MarkScheduledPostStatusTerminal) error {
	result, err := trx.Execute(`
		UPDATE post_status_schedules
		SET status = $3, conflict_status = $4, error_message = $5,
		    processed_at = now(), updated_at = now()
		WHERE id = $1 AND tenant_id = $2 AND status = $6
	`, c.ScheduleID, c.TenantID, c.Status, c.ConflictStatus, c.ErrorMessage, entity.SchedulePending)
	if err != nil {
		return errors.Wrap(err, "failed to mark scheduled status change as '%s'", c.Status)
	}
	if result == 0 {
		return errors.Wrap(app.ErrNotFound, "pending scheduled status change '%d' vanished during execution", c.ScheduleID)
	}
	return nil
}

func failSchedule(trx *dbx.Trx, scheduleID, tenantID int, message string) error {
	return markTerminal(trx, &cmd.MarkScheduledPostStatusTerminal{
		ScheduleID:   scheduleID,
		TenantID:     tenantID,
		Status:       entity.ScheduleFailed,
		ErrorMessage: message,
	})
}

func getTenantByIDForSchedule(trx *dbx.Trx, tenantID int) (*entity.Tenant, error) {
	row := struct {
		ID     int               `db:"id"`
		Name   string            `db:"name"`
		Status enum.TenantStatus `db:"status"`
	}{}
	if err := trx.Get(&row, "SELECT id, name, status FROM tenants WHERE id = $1", tenantID); err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return nil, app.ErrNotFound
		}
		return nil, errors.Wrap(err, "failed to get tenant '%d'", tenantID)
	}
	return &entity.Tenant{ID: row.ID, Name: row.Name, Status: row.Status}, nil
}
