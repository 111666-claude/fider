package apiv1

import (
	"net/http"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
)

// filterVisibleFields drops admin-only field configuration for non-staff
// callers. Administrators and collaborators see everything.
func filterVisibleFields(fields []*entity.CustomField, viewer *entity.User) []*entity.CustomField {
	staff := viewer != nil && viewer.IsCollaborator()
	if staff {
		return fields
	}
	visible := make([]*entity.CustomField, 0, len(fields))
	for _, field := range fields {
		if field != nil && !field.AdminOnly {
			visible = append(visible, field)
		}
	}
	return visible
}

// toCmdCustomFieldValues converts action-resolved, validated values into the
// command payload persisted by the sqlstore layer.
func toCmdCustomFieldValues(resolved []actions.ResolvedCustomFieldValue) []*cmd.PostCustomFieldValue {
	values := make([]*cmd.PostCustomFieldValue, 0, len(resolved))
	for _, item := range resolved {
		if item.Field == nil {
			continue
		}
		values = append(values, &cmd.PostCustomFieldValue{
			FieldID: item.Field.ID,
			Value:   item.Value,
		})
	}
	return values
}

// ListCustomFields returns the full field configuration for the current tenant
// (including inactive and admin-only fields). Admin only via route middleware.
func ListCustomFields() web.HandlerFunc {
	return func(c *web.Context) error {
		q := &query.ListCustomFields{}
		if err := bus.Dispatch(c, q); err != nil {
			return c.Failure(err)
		}
		return c.Ok(q.Result)
	}
}

// ListApplicableCustomFields returns the active fields usable by the post form.
// With ?tags=slug1&tags=slug2 it returns fields bound to any of those tags;
// without tags it returns every active field. Admin-only fields are hidden from
// non-staff callers.
func ListApplicableCustomFields() web.HandlerFunc {
	return func(c *web.Context) error {
		tagSlugs := c.QueryParamAsArray("tags")

		if len(tagSlugs) > 0 {
			q := &query.GetCustomFieldsForTags{TagSlugs: tagSlugs}
			if err := bus.Dispatch(c, q); err != nil {
				return c.Failure(err)
			}
			return c.Ok(filterVisibleFields(q.Result, c.User()))
		}

		q := &query.ListCustomFields{}
		if err := bus.Dispatch(c, q); err != nil {
			return c.Failure(err)
		}
		active := make([]*entity.CustomField, 0, len(q.Result))
		for _, field := range q.Result {
			if field.IsActive {
				active = append(active, field)
			}
		}
		return c.Ok(filterVisibleFields(active, c.User()))
	}
}

// CreateCustomField creates a field configuration.
func CreateCustomField() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.CreateCustomField)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		create := &cmd.CreateCustomField{
			Key:       action.Key,
			Name:      action.Name,
			Type:      action.Type,
			Required:  action.Required,
			AdminOnly: action.AdminOnly,
			SortOrder: action.SortOrder,
			TagSlugs:  action.Tags,
			CreatedBy: c.User(),
		}
		if err := bus.Dispatch(c, create); err != nil {
			return c.Failure(err)
		}
		return c.Ok(create.Result)
	}
}

// UpdateCustomField updates a field configuration with optional optimistic
// concurrency via the request body's revision.
func UpdateCustomField() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.UpdateCustomField)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		update := &cmd.UpdateCustomField{
			FieldID:   action.ID,
			Revision:  action.Revision,
			Name:      action.Name,
			Type:      action.Type,
			Required:  action.Required,
			AdminOnly: action.AdminOnly,
			SortOrder: action.SortOrder,
			TagSlugs:  action.Tags,
			UpdatedBy: c.User(),
		}
		if err := bus.Dispatch(c, update); err != nil {
			if errors.Cause(err) == app.ErrConflict {
				currentRevision := int64(0)
				if update.Result != nil {
					currentRevision = update.Result.Revision
				}
				return c.JSON(http.StatusConflict, web.Map{
					"errors": []web.Map{{
						"field":   "revision",
						"message": "The field configuration was changed by another request; reload it and try again",
					}},
					"current":  update.Result,
					"revision": currentRevision,
				})
			}
			return c.Failure(err)
		}
		return c.Ok(update.Result)
	}
}

// DeactivateCustomField takes a field offline. Stored values are preserved.
func DeactivateCustomField() web.HandlerFunc {
	return setCustomFieldActive(false)
}

// ActivateCustomField brings an offline field back online.
func ActivateCustomField() web.HandlerFunc {
	return setCustomFieldActive(true)
}

func setCustomFieldActive(active bool) web.HandlerFunc {
	return func(c *web.Context) error {
		id, err := c.ParamAsInt("id")
		if err != nil {
			return c.NotFound()
		}

		command := &cmd.SetCustomFieldActive{
			FieldID:   id,
			Active:    active,
			UpdatedBy: c.User(),
		}
		if err := bus.Dispatch(c, command); err != nil {
			return c.Failure(err)
		}
		return c.Ok(command.Result)
	}
}

// CustomFieldAffectedPosts previews the posts holding values for a field before
// it is taken offline.
func CustomFieldAffectedPosts() web.HandlerFunc {
	return func(c *web.Context) error {
		id, err := c.ParamAsInt("id")
		if err != nil {
			return c.NotFound()
		}

		q := &query.GetCustomFieldAffectedPosts{FieldID: id}
		if err := bus.Dispatch(c, q); err != nil {
			return c.Failure(err)
		}
		return c.Ok(web.Map{
			"fieldId": id,
			"total":   q.Total,
			"posts":   q.Result,
		})
	}
}
