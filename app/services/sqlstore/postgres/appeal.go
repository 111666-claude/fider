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
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/services/sqlstore/dbEntities"
)

type dbPostAppeal struct {
	ID               int              `db:"id"`
	PostID           int              `db:"post_id"`
	Reason           string           `db:"reason"`
	Status           string           `db:"status"`
	User             *dbEntities.User `db:"user"`
	OriginalResponse dbx.NullString   `db:"original_response"`
	DeclinedBy       *dbEntities.User `db:"declined_by_user"`
	DeclinedAt       dbx.NullTime     `db:"declined_at"`
	CreatedAt        time.Time        `db:"created_at"`
	ResolvedAt       dbx.NullTime     `db:"resolved_at"`
	ResolvedBy       *dbEntities.User `db:"resolved_by_user"`
}

func (a *dbPostAppeal) toModel(ctx context.Context) *entity.PostAppeal {
	appeal := &entity.PostAppeal{
		ID:        a.ID,
		PostID:    a.PostID,
		Reason:    a.Reason,
		Status:    enum.AppealStatus(a.Status),
		User:      a.User.ToModel(ctx),
		CreatedAt: a.CreatedAt,
	}
	if a.OriginalResponse.Valid {
		appeal.OriginalResponse = a.OriginalResponse.String
	}
	if a.DeclinedBy != nil && a.DeclinedBy.ID.Valid {
		appeal.DeclinedBy = a.DeclinedBy.ToModel(ctx)
	}
	if a.DeclinedAt.Valid {
		declinedAt := a.DeclinedAt.Time
		appeal.DeclinedAt = &declinedAt
	}
	if a.ResolvedAt.Valid {
		resolvedAt := a.ResolvedAt.Time
		appeal.ResolvedAt = &resolvedAt
	}
	if a.ResolvedBy != nil && a.ResolvedBy.ID.Valid {
		appeal.ResolvedBy = a.ResolvedBy.ToModel(ctx)
	}
	return appeal
}

const sqlSelectAppeal = `
	SELECT a.id, a.post_id, a.reason, a.status, a.original_response, a.declined_at, a.created_at, a.resolved_at,
		u.id AS user_id,
		u.name AS user_name,
		u.email AS user_email,
		u.role AS user_role,
		u.status AS user_status,
		u.avatar_type AS user_avatar_type,
		u.avatar_bkey AS user_avatar_bkey,
		d.id AS declined_by_user_id,
		d.name AS declined_by_user_name,
		d.email AS declined_by_user_email,
		d.role AS declined_by_user_role,
		d.status AS declined_by_user_status,
		d.avatar_type AS declined_by_user_avatar_type,
		d.avatar_bkey AS declined_by_user_avatar_bkey,
		r.id AS resolved_by_user_id,
		r.name AS resolved_by_user_name,
		r.email AS resolved_by_user_email,
		r.role AS resolved_by_user_role,
		r.status AS resolved_by_user_status,
		r.avatar_type AS resolved_by_user_avatar_type,
		r.avatar_bkey AS resolved_by_user_avatar_bkey
	FROM post_appeals a
	INNER JOIN users u ON u.id = a.user_id AND u.tenant_id = a.tenant_id
	LEFT JOIN users d ON d.id = a.declined_by AND d.tenant_id = a.tenant_id
	LEFT JOIN users r ON r.id = a.resolved_by AND r.tenant_id = a.tenant_id
`

func submitAppeal(ctx context.Context, c *cmd.SubmitAppeal) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		var originalResponse dbx.NullString
		var declinedAt dbx.NullTime
		var declinedBy dbx.NullInt
		if c.Post.Response != nil {
			originalResponse = dbx.NullString{NullString: sql.NullString{String: c.Post.Response.Text, Valid: true}}
			declinedAt = dbx.NullTime{NullTime: sql.NullTime{Time: c.Post.Response.RespondedAt, Valid: true}}
		}
		if c.Post.ModerationDeclinedBy != nil {
			declinedBy = dbx.NullInt{NullInt64: sql.NullInt64{Int64: int64(*c.Post.ModerationDeclinedBy), Valid: true}}
		}

		// ON CONFLICT DO NOTHING keeps the original appeal record intact:
		// a post gets exactly one appeal, concurrent submissions can't duplicate it
		var id int
		err := trx.Scalar(&id, `
			INSERT INTO post_appeals (tenant_id, post_id, user_id, reason, status, original_response, declined_by, declined_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (tenant_id, post_id) DO NOTHING
			RETURNING id`,
			tenant.ID, c.Post.ID, user.ID, c.Reason, string(enum.AppealPending),
			originalResponse, declinedBy, declinedAt, time.Now(),
		)
		if errors.Cause(err) == app.ErrNotFound {
			return app.ErrConflict
		}
		if err != nil {
			return errors.Wrap(err, "failed to submit appeal")
		}

		c.Result = &entity.PostAppeal{
			ID:               id,
			PostID:           c.Post.ID,
			Reason:           c.Reason,
			Status:           enum.AppealPending,
			User:             user,
			OriginalResponse: originalResponse.String,
			CreatedAt:        time.Now(),
		}
		if c.Post.ModerationDeclinedBy != nil && c.Post.Response != nil && c.Post.Response.User != nil {
			c.Result.DeclinedBy = c.Post.Response.User
			declinedAt := c.Post.Response.RespondedAt
			c.Result.DeclinedAt = &declinedAt
		}
		return nil
	})
}

func withdrawAppeal(ctx context.Context, c *cmd.WithdrawAppeal) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		rows, err := trx.Execute(`
			UPDATE post_appeals SET status = $3, resolved_at = $4
			WHERE tenant_id = $1 AND post_id = $2 AND user_id = $5 AND status = $6`,
			tenant.ID, c.PostID, string(enum.AppealWithdrawn), time.Now(), user.ID, string(enum.AppealPending))
		if err != nil {
			return errors.Wrap(err, "failed to withdraw appeal")
		}
		c.Result = rows > 0
		return nil
	})
}

func resolveAppeal(ctx context.Context, c *cmd.ResolveAppeal) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		newStatus := enum.AppealUpheld
		if c.Approve {
			newStatus = enum.AppealApproved
		}

		// The status guard makes the ruling atomic: of two concurrent rulings
		// only the first UPDATE matches a still-pending appeal
		rows, err := trx.Execute(`
			UPDATE post_appeals SET status = $3, resolved_at = $4, resolved_by = $5
			WHERE id = $1 AND tenant_id = $2 AND status = $6`,
			c.AppealID, tenant.ID, string(newStatus), time.Now(), user.ID, string(enum.AppealPending))
		if err != nil {
			return errors.Wrap(err, "failed to resolve appeal")
		}
		c.Result = rows > 0
		return nil
	})
}

func restoreDeclinedPost(ctx context.Context, c *cmd.RestoreDeclinedPost) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		// moderation_declined_by is deliberately kept: it is the original
		// moderation record and must survive the appeal
		_, err := trx.Execute(`
			UPDATE posts
			SET status = $3, is_approved = true, response = NULL, response_date = NULL, response_user_id = NULL
			WHERE id = $1 AND tenant_id = $2 AND moderation_declined_by IS NOT NULL`,
			c.PostID, tenant.ID, enum.PostOpen)
		if err != nil {
			return errors.Wrap(err, "failed to restore declined post")
		}
		return nil
	})
}

func getAppealByPost(ctx context.Context, q *query.GetAppealByPost) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		var appeal dbPostAppeal
		err := trx.Get(&appeal, sqlSelectAppeal+`
			WHERE a.tenant_id = $1 AND a.post_id = $2`, tenant.ID, q.PostID)
		if errors.Cause(err) == app.ErrNotFound {
			q.Result = nil
			return nil
		}
		if err != nil {
			return errors.Wrap(err, "failed to get appeal for post with id '%d'", q.PostID)
		}
		q.Result = appeal.toModel(ctx)
		return nil
	})
}

func getAppealByID(ctx context.Context, q *query.GetAppealByID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		var appeal dbPostAppeal
		err := trx.Get(&appeal, sqlSelectAppeal+`
			WHERE a.tenant_id = $1 AND a.id = $2`, tenant.ID, q.AppealID)
		if err != nil {
			return errors.Wrap(err, "failed to get appeal with id '%d'", q.AppealID)
		}
		q.Result = appeal.toModel(ctx)
		return nil
	})
}

func getPendingAppeals(ctx context.Context, q *query.GetPendingAppeals) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = make([]*query.AppealItem, 0)

		var appeals []*dbPostAppeal
		err := trx.Select(&appeals, sqlSelectAppeal+`
			WHERE a.tenant_id = $1 AND a.status = $2
			ORDER BY a.created_at ASC`, tenant.ID, string(enum.AppealPending))
		if err != nil {
			return errors.Wrap(err, "failed to get pending appeals")
		}

		for _, appeal := range appeals {
			var post struct {
				Number int    `db:"number"`
				Slug   string `db:"slug"`
				Title  string `db:"title"`
			}
			err := trx.Get(&post, `SELECT number, slug, title FROM posts WHERE tenant_id = $1 AND id = $2`, tenant.ID, appeal.PostID)
			if err != nil {
				return errors.Wrap(err, "failed to get post for appeal with id '%d'", appeal.ID)
			}
			q.Result = append(q.Result, &query.AppealItem{
				Appeal:     appeal.toModel(ctx),
				PostID:     appeal.PostID,
				PostNumber: post.Number,
				PostSlug:   post.Slug,
				PostTitle:  post.Title,
			})
		}
		return nil
	})
}

func getPendingAppealCount(ctx context.Context, q *query.GetPendingAppealCount) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		return trx.Get(&q.Result, `
			SELECT COUNT(*) FROM post_appeals WHERE tenant_id = $1 AND status = $2`,
			tenant.ID, string(enum.AppealPending))
	})
}
