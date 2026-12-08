package handlers

import (
	"net/http"

	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/web"
)

// ManageCustomFields renders the administrator page for configuring the
// tenant's tag-scoped feedback custom fields.
func ManageCustomFields() web.HandlerFunc {
	return func(c *web.Context) error {
		listFields := &query.ListCustomFields{}
		if err := bus.Dispatch(c, listFields); err != nil {
			return c.Failure(err)
		}

		listTags := &query.GetAllTags{}
		if err := bus.Dispatch(c, listTags); err != nil {
			return c.Failure(err)
		}

		return c.Page(http.StatusOK, web.Props{
			Page:  "Administration/pages/CustomFields.page",
			Title: "Custom Fields · Site Settings",
			Data: web.Map{
				"fields": listFields.Result,
				"tags":   listTags.Result,
			},
		})
	}
}
