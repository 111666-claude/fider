package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/services/sqlstore/dbEntities"
	"github.com/gosimple/slug"
	"github.com/lib/pq"
)

// tagColumns is the canonical list of tag columns selected by every tag query.
// parent_id is nullable; callers map it through dbEntities.Tag.ToModel.
const tagColumns = `t.id, t.name, t.slug, t.color, t.is_public, t.parent_id`

func getTagBySlug(ctx context.Context, q *query.GetTagBySlug) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		tag, err := queryTagBySlug(trx, tenant, q.Slug)
		q.Result = tag
		return err
	})
}

func getTagByID(ctx context.Context, q *query.GetTagByID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		tag, err := queryTagByID(trx, tenant.ID, q.ID)
		q.Result = tag
		return err
	})
}

func countChildTags(ctx context.Context, q *query.CountChildTags) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		err := trx.Get(&q.Result,
			`SELECT COUNT(*) FROM tags WHERE tenant_id = $1 AND parent_id = $2`,
			tenant.ID, q.ParentID)
		if err != nil {
			return errors.Wrap(err, "failed to count child tags")
		}
		return nil
	})
}

func getAssignedTags(ctx context.Context, q *query.GetAssignedTags) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = make([]*entity.Tag, 0)

		tags, err := queryTags(trx, `
			SELECT `+tagColumns+`
			FROM tags t
			INNER JOIN post_tags pt
			ON pt.tag_id = t.id
			AND pt.tenant_id = t.tenant_id
			WHERE pt.post_id = $1 AND t.tenant_id = $2
			ORDER BY t.name
		`, q.Post.ID, tenant.ID)

		if err != nil {
			return errors.Wrap(err, "failed get assigned tags")
		}

		q.Result = tags
		return nil
	})
}

func getAllTags(ctx context.Context, q *query.GetAllTags) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = make([]*entity.Tag, 0)

		condition := `AND t.is_public = true`
		if user != nil && user.IsCollaborator() {
			condition = ``
		}

		query := fmt.Sprintf(`
			SELECT %s
			FROM tags t
			WHERE t.tenant_id = $1 %s
			ORDER BY t.name
		`, tagColumns, condition)
		tags, err := queryTags(trx, query, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed get all tags")
		}

		q.Result = tags
		return nil
	})
}

func addNewTag(ctx context.Context, c *cmd.AddNewTag) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		c.Result = nil
		newSlug := slug.Make(c.Name)

		if err := validateTagParent(trx, tenant.ID, 0, c.ParentID); err != nil {
			return err
		}

		var parentID any
		if c.ParentID != 0 {
			parentID = c.ParentID
		}

		_, err := trx.Execute(`
			INSERT INTO tags (name, slug, color, is_public, parent_id, created_at, tenant_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id
		`, c.Name, newSlug, c.Color, c.IsPublic, parentID, time.Now(), tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to add new tag")
		}

		tag, err := queryTagBySlug(trx, tenant, newSlug)
		c.Result = tag
		return err
	})
}

func updateTag(ctx context.Context, c *cmd.UpdateTag) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		c.Result = nil
		newSlug := slug.Make(c.Name)

		if err := validateTagParent(trx, tenant.ID, c.TagID, c.ParentID); err != nil {
			return err
		}

		var parentID any
		if c.ParentID != 0 {
			parentID = c.ParentID
		}

		_, err := trx.Execute(`UPDATE tags SET name = $1, slug = $2, color = $3, is_public = $4, parent_id = $5
														 WHERE id = $6 AND tenant_id = $7`,
			c.Name, newSlug, c.Color, c.IsPublic, parentID, c.TagID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to update tag")
		}

		tag, err := queryTagBySlug(trx, tenant, newSlug)
		c.Result = tag
		return err
	})
}

func deleteTag(ctx context.Context, c *cmd.DeleteTag) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		// Detach child tags first so deleting a parent turns them into
		// top-level tags instead of orphaning them or violating the
		// composite tenant/parent foreign key. Their post associations
		// (post_tags rows keyed by tag id) are untouched.
		_, err := trx.Execute(`UPDATE tags SET parent_id = NULL WHERE parent_id = $1 AND tenant_id = $2`, c.Tag.ID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to detach child tags of tag with id '%d'", c.Tag.ID)
		}

		_, err = trx.Execute(`DELETE FROM post_tags WHERE tag_id = $1 AND tenant_id = $2`, c.Tag.ID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to remove tag with id '%d' from all posts", c.Tag.ID)
		}

		_, err = trx.Execute(`DELETE FROM tags WHERE id = $1 AND tenant_id = $2`, c.Tag.ID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to delete tag with id '%d'", c.Tag.ID)
		}
		return nil
	})
}

func assignTag(ctx context.Context, c *cmd.AssignTag) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		alreadyAssigned, err := trx.Exists("SELECT 1 FROM post_tags WHERE post_id = $1 AND tag_id = $2 AND tenant_id = $3", c.Post.ID, c.Tag.ID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to check if tag is already assigned")
		}

		if alreadyAssigned {
			return nil
		}

		_, err = trx.Execute(
			`INSERT INTO post_tags (tag_id, post_id, created_at, created_by_id, tenant_id) VALUES ($1, $2, $3, $4, $5)`,
			c.Tag.ID, c.Post.ID, time.Now(), user.ID, tenant.ID,
		)

		if err != nil {
			return errors.Wrap(err, "failed to assign tag to post")
		}
		return nil
	})
}

func unassignTag(ctx context.Context, c *cmd.UnassignTag) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		_, err := trx.Execute(
			`DELETE FROM post_tags WHERE tag_id = $1 AND post_id = $2 AND tenant_id = $3`,
			c.Tag.ID, c.Post.ID, tenant.ID,
		)

		if err != nil {
			return errors.Wrap(err, "failed to unassign tag from post")
		}
		return nil
	})
}

// validateTagParent enforces the optional two-level, tenant-scoped hierarchy.
// tagID is the tag being created (0) or updated; parentID == 0 clears the
// parent and always succeeds. It rejects self-parenting, cycles (which the
// two-level rules make impossible to form), parents from another tenant,
// parents that are themselves children (depth > 2), and moving a tag that
// already has children under another parent.
func validateTagParent(trx *dbx.Trx, tenantID, tagID, parentID int) error {
	if parentID == 0 {
		return nil
	}

	if tagID != 0 && parentID == tagID {
		return errors.Wrap(app.ErrInvalidTagParent, "tag %d cannot be its own parent", tagID)
	}

	var parent dbEntities.Tag
	err := trx.Get(&parent,
		`SELECT id, parent_id FROM tags WHERE id = $1 AND tenant_id = $2`,
		parentID, tenantID)
	if err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return errors.Wrap(app.ErrNotFound, "parent tag %d does not exist in tenant %d", parentID, tenantID)
		}
		return errors.Wrap(err, "failed to load parent tag %d", parentID)
	}

	if parent.ParentID.Valid && parent.ParentID.Int64 != 0 {
		return errors.Wrap(app.ErrInvalidTagParent, "parent tag %d is itself a child tag; only two levels are supported", parentID)
	}

	if tagID != 0 {
		var childCount int
		if err := trx.Get(&childCount,
			`SELECT COUNT(*) FROM tags WHERE parent_id = $1 AND tenant_id = $2`,
			tagID, tenantID); err != nil {
			return errors.Wrap(err, "failed to count child tags of tag %d", tagID)
		}
		if childCount > 0 {
			return errors.Wrap(app.ErrInvalidTagParent, "tag %d has child tags and cannot be moved under another parent", tagID)
		}
	}

	return nil
}

// expandTagSlugFilter returns the requested tag slugs plus the slugs of all
// their descendants within the tenant. The hierarchy is two levels, but the
// recursive CTE also stays correct if the depth limit is relaxed later. The
// expansion runs in the same transaction as the post search, so the final
// filter, count-equivalent predicate and LIMIT pagination all happen against
// one consistent query-layer result.
func expandTagSlugFilter(trx *dbx.Trx, tenantID int, slugs []string) ([]string, error) {
	tags := []*dbEntities.Tag{}
	err := trx.Select(&tags, `
		WITH RECURSIVE tag_tree AS (
			SELECT id, slug, parent_id
			FROM tags
			WHERE tenant_id = $1 AND slug = ANY($2)
			UNION ALL
			SELECT t.id, t.slug, t.parent_id
			FROM tags t
			INNER JOIN tag_tree tt ON t.parent_id = tt.id
			WHERE t.tenant_id = $1
		)
		SELECT slug FROM tag_tree
	`, tenantID, pq.Array(slugs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to expand tag filter to descendants")
	}

	expanded := make([]string, 0, len(tags))
	for _, tag := range tags {
		expanded = append(expanded, tag.Slug)
	}
	return expanded, nil
}

func queryTagBySlug(trx *dbx.Trx, tenant *entity.Tenant, slug string) (*entity.Tag, error) {
	tag := dbEntities.Tag{}

	err := trx.Get(&tag, "SELECT "+tagColumns+" FROM tags t WHERE t.tenant_id = $1 AND t.slug = $2", tenant.ID, slug)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get tag with slug '%s'", slug)
	}

	return tag.ToModel(), nil
}

func queryTagByID(trx *dbx.Trx, tenantID, id int) (*entity.Tag, error) {
	tag := dbEntities.Tag{}

	err := trx.Get(&tag, "SELECT "+tagColumns+" FROM tags t WHERE t.tenant_id = $1 AND t.id = $2", tenantID, id)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get tag with id '%d'", id)
	}

	return tag.ToModel(), nil
}

func queryTags(trx *dbx.Trx, query string, args ...any) ([]*entity.Tag, error) {
	tags := []*dbEntities.Tag{}
	err := trx.Select(&tags, query, args...)
	if err != nil {
		return nil, err
	}

	var result = make([]*entity.Tag, len(tags))
	for i, tag := range tags {
		result[i] = tag.ToModel()
	}
	return result, nil
}
