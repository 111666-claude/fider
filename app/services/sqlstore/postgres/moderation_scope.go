package postgres

import (
	"context"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/lib/pq"
)

// scopeRow is one (user, tag) scope pair joined with its tag.
type scopeRow struct {
	UserID int    `db:"user_id"`
	TagID  int    `db:"tag_id"`
	Slug   string `db:"slug"`
	Name   string `db:"name"`
	Color  string `db:"color"`
}

// getModerationScope loads the scope tags of one collaborator.
func getModerationScope(ctx context.Context, q *query.GetModerationScope) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, _ *entity.User) error {
		rows := []*scopeRow{}
		err := trx.Select(&rows, `
			SELECT mts.user_id, t.id AS tag_id, t.slug, t.name, t.color
			FROM moderator_tag_scopes mts
			INNER JOIN tags t ON t.id = mts.tag_id AND t.tenant_id = mts.tenant_id
			WHERE mts.tenant_id = $1 AND mts.user_id = $2
			ORDER BY t.name`, tenant.ID, q.UserID)
		if err != nil {
			return errors.Wrap(err, "failed to get moderation scope for user '%d'", q.UserID)
		}

		// Distinguish "no scope row" (nil: tenant-wide) from "explicitly empty"
		// which cannot currently occur because rows are only inserted for real
		// tags, but keeping the distinction in the contract costs nothing.
		if len(rows) == 0 {
			q.Result = nil
			return nil
		}

		q.Result = make([]*entity.Tag, 0, len(rows))
		for _, row := range rows {
			q.Result = append(q.Result, scopeRowToTag(row))
		}
		return nil
	})
}

// getModerationScopes loads the scopes of every scoped collaborator in the tenant.
func getModerationScopes(ctx context.Context, q *query.GetModerationScopes) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, _ *entity.User) error {
		rows := []*scopeRow{}
		err := trx.Select(&rows, `
			SELECT mts.user_id, t.id AS tag_id, t.slug, t.name, t.color
			FROM moderator_tag_scopes mts
			INNER JOIN tags t ON t.id = mts.tag_id AND t.tenant_id = mts.tenant_id
			INNER JOIN users u ON u.id = mts.user_id AND u.tenant_id = mts.tenant_id
			WHERE mts.tenant_id = $1 AND u.role = $2
			ORDER BY mts.user_id, t.name`, tenant.ID, enum.RoleCollaborator)
		if err != nil {
			return errors.Wrap(err, "failed to get all moderation scopes")
		}

		q.Result = make(map[int][]*entity.Tag)
		for _, row := range rows {
			q.Result[row.UserID] = append(q.Result[row.UserID], scopeRowToTag(row))
		}
		return nil
	})
}

// getScopedModeratorIDs returns collaborators whose scope intersects the given tags.
func getScopedModeratorIDs(ctx context.Context, q *query.GetScopedModeratorIDs) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, _ *entity.User) error {
		q.Result = []int{}
		if len(q.TagIDs) == 0 {
			return nil
		}

		ids := []int{}
		err := trx.Select(&ids, `
			SELECT DISTINCT mts.user_id
			FROM moderator_tag_scopes mts
			INNER JOIN users u ON u.id = mts.user_id AND u.tenant_id = mts.tenant_id
			WHERE mts.tenant_id = $1
			  AND u.role = $2
			  AND mts.tag_id = ANY($3)
			ORDER BY mts.user_id`, tenant.ID, enum.RoleCollaborator, pq.Array(q.TagIDs))
		if err != nil {
			return errors.Wrap(err, "failed to get scoped moderator IDs")
		}
		q.Result = ids
		return nil
	})
}

// setModerationScope replaces the whole scope of one collaborator in one transaction.
func setModerationScope(ctx context.Context, c *cmd.SetModerationScope) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, _ *entity.User) error {
		if _, err := trx.Execute(
			"DELETE FROM moderator_tag_scopes WHERE tenant_id = $1 AND user_id = $2",
			tenant.ID, c.UserID,
		); err != nil {
			return errors.Wrap(err, "failed to clear moderation scope for user '%d'", c.UserID)
		}

		for _, tagID := range c.TagIDs {
			// The tenant_id match on tags prevents cross-tenant tag IDs.
			if _, err := trx.Execute(`
				INSERT INTO moderator_tag_scopes (tenant_id, user_id, tag_id)
				SELECT $1, $2, t.id FROM tags t
				WHERE t.id = $3 AND t.tenant_id = $1`,
				tenant.ID, c.UserID, tagID); err != nil {
				return errors.Wrap(err, "failed to add tag '%d' to moderation scope", tagID)
			}
		}
		return nil
	})
}

func scopeRowToTag(row *scopeRow) *entity.Tag {
	return &entity.Tag{
		ID:       row.TagID,
		Name:     row.Name,
		Slug:     row.Slug,
		Color:    row.Color,
		IsPublic: false, // not loaded in scope queries; visibility is irrelevant here
	}
}
