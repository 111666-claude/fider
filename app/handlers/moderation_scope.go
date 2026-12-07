package handlers

import (
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/web"
)

// GetModerationScope returns the tag scope of one collaborator. An empty list
// means the collaborator moderates the whole tenant (the default).
func GetModerationScope() web.HandlerFunc {
	return func(c *web.Context) error {
		userID, err := c.ParamAsInt("userID")
		if err != nil {
			return c.NotFound()
		}

		scopeQuery := &query.GetModerationScope{UserID: userID}
		if err := bus.Dispatch(c, scopeQuery); err != nil {
			return c.Failure(err)
		}

		tags := scopeQuery.Result
		if tags == nil {
			tags = []*entity.Tag{}
		}
		return c.Ok(web.Map{"tags": tags})
	}
}

// SetModerationScope replaces the tag scope of one collaborator. Administrator
// only; the action enforces that the caller cannot target themselves and that
// the target is a collaborator of the current tenant.
func SetModerationScope() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.SetModerationScope)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		if err := bus.Dispatch(c, action.ToCommand()); err != nil {
			return c.Failure(err)
		}
		return c.Ok(web.Map{})
	}
}
