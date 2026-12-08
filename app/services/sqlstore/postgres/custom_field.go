package postgres

import (
	"context"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/services/sqlstore/dbEntities"
)

// customFieldSelectColumns is the shared projection of custom_fields with the
// aggregated tag bindings used by every field query.
const customFieldSelectColumns = `
	SELECT cf.id,
		   cf.field_key,
		   cf.name,
		   cf.field_type,
		   cf.is_required,
		   cf.is_admin_only,
		   cf.is_active,
		   cf.sort_order,
		   cf.revision,
		   cf.created_at,
		   cf.updated_at,
		   COALESCE((SELECT ARRAY_AGG(cft.tag_id ORDER BY cft.tag_id)
		               FROM custom_field_tags cft
		              WHERE cft.custom_field_id = cf.id AND cft.tenant_id = cf.tenant_id), '{}') AS tag_ids,
		   COALESCE((SELECT ARRAY_AGG(t.slug ORDER BY t.name)
		               FROM custom_field_tags cft
		               INNER JOIN tags t ON t.id = cft.tag_id AND t.tenant_id = cft.tenant_id
		              WHERE cft.custom_field_id = cf.id AND cft.tenant_id = cf.tenant_id), '{}') AS tag_slugs
	FROM custom_fields cf`

func listCustomFields(ctx context.Context, q *query.ListCustomFields) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		rows := []*dbEntities.CustomField{}
		err := trx.Select(&rows, customFieldSelectColumns+`
			WHERE cf.tenant_id = $1
			ORDER BY cf.sort_order, cf.id`, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to list custom fields")
		}
		q.Result = make([]*entity.CustomField, len(rows))
		for i, row := range rows {
			q.Result[i] = row.ToModel()
		}
		return nil
	})
}

func getCustomFieldByID(ctx context.Context, q *query.GetCustomFieldByID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		field, err := queryCustomFieldByID(trx, tenant.ID, q.FieldID)
		if err != nil {
			return err
		}
		q.Result = field
		return nil
	})
}

func getCustomFieldByKey(ctx context.Context, q *query.GetCustomFieldByKey) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		row := dbEntities.CustomField{}
		err := trx.Get(&row, customFieldSelectColumns+`
			WHERE cf.tenant_id = $1 AND cf.field_key = $2`, tenant.ID, q.Key)
		if err != nil {
			return errors.Wrap(err, "failed to get custom field by key '%s'", q.Key)
		}
		q.Result = row.ToModel()
		return nil
	})
}

func getCustomFieldsForTags(ctx context.Context, q *query.GetCustomFieldsForTags) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = []*entity.CustomField{}
		if len(q.TagSlugs) == 0 {
			return nil
		}

		lock := ""
		if q.LockRows {
			lock = " FOR UPDATE OF cf"
		}

		rows := []*dbEntities.CustomField{}
		err := trx.Select(&rows, customFieldSelectColumns+`
			WHERE cf.tenant_id = $1
			  AND cf.is_active = TRUE
			  AND EXISTS (
				SELECT 1
				FROM custom_field_tags cft
				INNER JOIN tags t ON t.id = cft.tag_id AND t.tenant_id = cft.tenant_id
				WHERE cft.custom_field_id = cf.id
				  AND cft.tenant_id = cf.tenant_id
				  AND t.slug = ANY($2)
			  )
			ORDER BY cf.sort_order, cf.id`+lock, tenant.ID, q.TagSlugs)
		if err != nil {
			return errors.Wrap(err, "failed to get custom fields for tags")
		}
		q.Result = make([]*entity.CustomField, len(rows))
		for i, row := range rows {
			q.Result[i] = row.ToModel()
		}
		return nil
	})
}

func listCustomFieldValuesByPostIDs(ctx context.Context, q *query.ListCustomFieldValuesByPostIDs) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		return listCustomFieldValuesByPostIDsInTrx(trx, tenant.ID, user, q)
	})
}

func getPostCustomFieldValues(ctx context.Context, q *query.GetPostCustomFieldValues) error {
	valuesQuery := &query.ListCustomFieldValuesByPostIDs{
		PostIDs:       []int{q.PostID},
		ViewerIsStaff: q.ViewerIsStaff,
	}
	if err := listCustomFieldValuesByPostIDs(ctx, valuesQuery); err != nil {
		return err
	}
	q.Result = valuesQuery.Result[q.PostID]
	if q.Result == nil {
		q.Result = []*entity.CustomFieldValue{}
	}
	return nil
}

func getCustomFieldAffectedPosts(ctx context.Context, q *query.GetCustomFieldAffectedPosts) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		rows := []*dbEntities.CustomFieldAffectedPost{}
		err := trx.Select(&rows, `
			SELECT p.id AS post_id,
				   p.number,
				   p.title,
				   p.slug,
				   p.created_at,
				   pcfv.updated_at AS updated_at,
				   pcfv.value,
				   COALESCE(u.name, '') AS author_name
			FROM post_custom_field_values pcfv
			INNER JOIN posts p ON p.id = pcfv.post_id AND p.tenant_id = pcfv.tenant_id
			LEFT JOIN users u ON u.id = p.user_id AND u.tenant_id = p.tenant_id
			WHERE pcfv.tenant_id = $1
			  AND pcfv.custom_field_id = $2
			  AND p.status <> $3
			ORDER BY p.id DESC
			LIMIT 500`, tenant.ID, q.FieldID, int(enum.PostDeleted))
		if err != nil {
			return errors.Wrap(err, "failed to get affected posts for custom field")
		}
		q.Total = len(rows)
		q.Result = make([]*entity.CustomFieldAffectedPost, len(rows))
		for i, row := range rows {
			q.Result[i] = row.ToModel()
		}
		return nil
	})
}

func createCustomField(ctx context.Context, c *cmd.CreateCustomField) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		c.Result = nil

		var id int
		err := trx.Get(&id, `
			INSERT INTO custom_fields
				(tenant_id, field_key, name, field_type, is_required, is_admin_only, is_active, sort_order, revision, created_by_id, updated_by_id, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, TRUE, $7, 1, $8, $8, NOW(), NOW())
			RETURNING id`,
			tenant.ID, c.Key, c.Name, c.Type, c.Required, c.AdminOnly, c.SortOrder, userIDOrNil(user, c.CreatedBy))
		if err != nil {
			return errors.Wrap(err, "failed to create custom field")
		}

		tagIDs, err := resolveTagIDs(trx, tenant.ID, c.TagSlugs)
		if err != nil {
			return err
		}
		if err := replaceFieldTags(trx, tenant.ID, id, tagIDs); err != nil {
			return err
		}

		field, err := queryCustomFieldByID(trx, tenant.ID, id)
		if err != nil {
			return err
		}
		c.Result = field
		return nil
	})
}

func updateCustomField(ctx context.Context, c *cmd.UpdateCustomField) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		c.Result = nil
		updatedBy := userIDOrNil(user, c.UpdatedBy)

		var rows int64
		var err error
		if c.Revision != nil {
			rows, err = trx.Execute(`
				UPDATE custom_fields
				   SET name = $3, field_type = $4, is_required = $5, is_admin_only = $6,
				       sort_order = $7, updated_at = NOW(), updated_by_id = $8, revision = revision + 1
				 WHERE id = $1 AND tenant_id = $2 AND revision = $9`,
				c.FieldID, tenant.ID, c.Name, c.Type, c.Required, c.AdminOnly, c.SortOrder, updatedBy, *c.Revision)
		} else {
			rows, err = trx.Execute(`
				UPDATE custom_fields
				   SET name = $3, field_type = $4, is_required = $5, is_admin_only = $6,
				       sort_order = $7, updated_at = NOW(), updated_by_id = $8, revision = revision + 1
				 WHERE id = $1 AND tenant_id = $2`,
				c.FieldID, tenant.ID, c.Name, c.Type, c.Required, c.AdminOnly, c.SortOrder, updatedBy)
		}
		if err != nil {
			return errors.Wrap(err, "failed to update custom field")
		}

		if rows == 0 {
			current, getErr := queryCustomFieldByID(trx, tenant.ID, c.FieldID)
			if getErr != nil {
				return getErr
			}
			c.Result = current
			return errors.Wrap(app.ErrConflict,
				"custom field %d was changed by another request; current revision is %d",
				c.FieldID, current.Revision)
		}

		tagIDs, err := resolveTagIDs(trx, tenant.ID, c.TagSlugs)
		if err != nil {
			return err
		}
		if err := replaceFieldTags(trx, tenant.ID, c.FieldID, tagIDs); err != nil {
			return err
		}

		field, err := queryCustomFieldByID(trx, tenant.ID, c.FieldID)
		if err != nil {
			return err
		}
		c.Result = field
		return nil
	})
}

func setCustomFieldActive(ctx context.Context, c *cmd.SetCustomFieldActive) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		c.Result = nil
		rows, err := trx.Execute(`
			UPDATE custom_fields
			   SET is_active = $3, updated_at = NOW(), updated_by_id = $4
			 WHERE id = $1 AND tenant_id = $2`,
			c.FieldID, tenant.ID, c.Active, userIDOrNil(user, c.UpdatedBy))
		if err != nil {
			return errors.Wrap(err, "failed to set custom field active state")
		}
		if rows == 0 {
			return app.ErrNotFound
		}

		field, err := queryCustomFieldByID(trx, tenant.ID, c.FieldID)
		if err != nil {
			return err
		}
		c.Result = field
		return nil
	})
}

func savePostCustomFieldValues(ctx context.Context, c *cmd.SavePostCustomFieldValues) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		postID := 0
		if c.Post != nil {
			postID = c.Post.ID
		}
		return upsertPostCustomFieldValues(trx, tenant.ID, postID, c.Values, userIDOrNil(user, c.User))
	})
}

// upsertPostCustomFieldValues inserts or updates the given values. Values are
// keyed by field ID; only the supplied fields are touched.
func upsertPostCustomFieldValues(trx *dbx.Trx, tenantID, postID int, values []*cmd.PostCustomFieldValue, actorID any) error {
	for _, value := range values {
		if value == nil || value.FieldID == 0 {
			continue
		}
		_, err := trx.Execute(`
			INSERT INTO post_custom_field_values
				(tenant_id, post_id, custom_field_id, value, created_by_id, updated_by_id, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $5, NOW(), NOW())
			ON CONFLICT (post_id, custom_field_id) DO UPDATE
			   SET value = EXCLUDED.value,
				   updated_by_id = EXCLUDED.updated_by_id,
				   updated_at = NOW()`,
			tenantID, postID, value.FieldID, value.Value, actorID)
		if err != nil {
			return errors.Wrap(err, "failed to save custom field value for post %d / field %d", postID, value.FieldID)
		}
	}
	return nil
}

// attachPostCustomFields loads and attaches custom field values to the given
// posts in a single query. Admin-only values are hidden from non-staff viewers.
func attachPostCustomFields(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User, posts []*entity.Post) error {
	if len(posts) == 0 {
		return nil
	}

	postIDs := make([]int, 0, len(posts))
	byID := make(map[int]*entity.Post, len(posts))
	for _, post := range posts {
		if post == nil {
			continue
		}
		postIDs = append(postIDs, post.ID)
		byID[post.ID] = post
	}
	if len(postIDs) == 0 {
		return nil
	}

	q := &query.ListCustomFieldValuesByPostIDs{PostIDs: postIDs}
	if err := listCustomFieldValuesByPostIDsInTrx(trx, tenant.ID, user, q); err != nil {
		return err
	}
	for postID, values := range q.Result {
		if post, ok := byID[postID]; ok {
			post.CustomFields = values
		}
	}
	return nil
}

// listCustomFieldValuesByPostIDsInTrx is the trx-scoped implementation shared by
// the bus query handler and the post read enrichment.
func listCustomFieldValuesByPostIDsInTrx(trx *dbx.Trx, tenantID int, user *entity.User, q *query.ListCustomFieldValuesByPostIDs) error {
	q.Result = map[int][]*entity.CustomFieldValue{}
	if len(q.PostIDs) == 0 {
		return nil
	}

	rows := []*dbEntities.PostCustomFieldValue{}
	err := trx.Select(&rows, `
		SELECT pcfv.post_id,
			   pcfv.custom_field_id AS field_id,
			   cf.field_key,
			   cf.name,
			   cf.field_type,
			   cf.is_required,
			   cf.is_admin_only,
			   cf.is_active,
			   cf.revision,
			   pcfv.value,
			   pcfv.updated_at
		FROM post_custom_field_values pcfv
		INNER JOIN custom_fields cf
			ON cf.id = pcfv.custom_field_id AND cf.tenant_id = pcfv.tenant_id
		WHERE pcfv.tenant_id = $1 AND pcfv.post_id = ANY($2)
		ORDER BY cf.sort_order, cf.id`, tenantID, q.PostIDs)
	if err != nil {
		return errors.Wrap(err, "failed to list post custom field values")
	}

	viewerStaff := q.ViewerIsStaff || (user != nil && user.IsCollaborator())
	for _, row := range rows {
		if row.AdminOnly && !viewerStaff {
			continue
		}
		q.Result[row.PostID] = append(q.Result[row.PostID], row.ToModel())
	}
	return nil
}

func queryCustomFieldByID(trx *dbx.Trx, tenantID, fieldID int) (*entity.CustomField, error) {
	row := dbEntities.CustomField{}
	err := trx.Get(&row, customFieldSelectColumns+`
		WHERE cf.tenant_id = $1 AND cf.id = $2`, tenantID, fieldID)
	if err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			return nil, app.ErrNotFound
		}
		return nil, errors.Wrap(err, "failed to get custom field by id '%d'", fieldID)
	}
	return row.ToModel(), nil
}

func resolveTagIDs(trx *dbx.Trx, tenantID int, slugs []string) ([]int, error) {
	tagIDs := make([]int, 0, len(slugs))
	for _, slug := range slugs {
		var id int
		err := trx.Scalar(&id, `SELECT id FROM tags WHERE tenant_id = $1 AND slug = $2`, tenantID, slug)
		if err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				return nil, errors.Wrap(app.ErrNotFound, "tag with slug '%s' not found", slug)
			}
			return nil, errors.Wrap(err, "failed to resolve tag slug '%s'", slug)
		}
		tagIDs = append(tagIDs, id)
	}
	return tagIDs, nil
}

func replaceFieldTags(trx *dbx.Trx, tenantID, fieldID int, tagIDs []int) error {
	if _, err := trx.Execute(`DELETE FROM custom_field_tags WHERE custom_field_id = $1 AND tenant_id = $2`, fieldID, tenantID); err != nil {
		return errors.Wrap(err, "failed to reset custom field tag bindings")
	}
	for _, tagID := range tagIDs {
		if _, err := trx.Execute(`
			INSERT INTO custom_field_tags (custom_field_id, tag_id, tenant_id, created_at)
			VALUES ($1, $2, $3, NOW())
			ON CONFLICT (custom_field_id, tag_id) DO NOTHING`, fieldID, tagID, tenantID); err != nil {
			return errors.Wrap(err, "failed to bind tag %d to custom field %d", tagID, fieldID)
		}
	}
	return nil
}

// userIDOrNil returns the actor ID for SQL nullable columns, preferring the
// request-context user over an explicitly supplied actor.
func userIDOrNil(ctxUser, explicit *entity.User) any {
	if ctxUser != nil {
		return ctxUser.ID
	}
	if explicit != nil {
		return explicit.ID
	}
	return nil
}

// userActorID returns the context user ID as a nullable SQL argument.
func userActorID(user *entity.User) any {
	return userIDOrNil(user, nil)
}
