package apiv1_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

// TestUID68SearchPostsHandler_IncludeChildrenParam verifies the HTTP layer maps the
// includeChildren / include_children query flags onto SearchPosts.IncludeChildren
// while keeping the tag slug array intact.
func TestUID68SearchPostsHandler_IncludeChildrenParam(t *testing.T) {
	RegisterT(t)

	var captured *query.SearchPosts
	bus.AddHandler(func(ctx context.Context, q *query.SearchPosts) error {
		captured = q
		return nil
	})

	for _, tc := range []struct {
		name string
		url  string
		want bool
	}{
		{"camelCase true", "http://demo.test.fider.io/api/v1/posts?tags=payment&includeChildren=true", true},
		{"snake alias true", "http://demo.test.fider.io/api/v1/posts?tags=payment&include_children=true", true},
		{"camelCase false", "http://demo.test.fider.io/api/v1/posts?tags=payment&includeChildren=false", false},
		{"absent", "http://demo.test.fider.io/api/v1/posts?tags=payment", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			captured = nil
			status, _ := mock.NewServer().
				OnTenant(mock.DemoTenant).
				WithURL(tc.url).
				Execute(apiv1.SearchPosts())

			Expect(status).Equals(http.StatusOK)
			Expect(captured).IsNotNil()
			Expect(captured.Tags).Equals([]string{"payment"})
			Expect(captured.IncludeChildren).Equals(tc.want)
		})
	}
}

// TestUID68CreateTagHandler_WithParentID verifies the parentId JSON field is bound
// onto cmd.AddNewTag.ParentID and that a valid root parent passes validation.
func TestUID68CreateTagHandler_WithParentID(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		q.Result = &entity.Tag{ID: 3, Name: "Payment", Slug: "payment", ParentID: 0}
		return nil
	})

	var addNewTag *cmd.AddNewTag
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewTag) error {
		addNewTag = c
		c.Result = &entity.Tag{ID: 10, Name: "Invoice", Slug: "invoice", Color: "00FF00", IsPublic: true, ParentID: 3}
		return nil
	})

	status, _ := mock.NewServer().
		AsUser(mock.JonSnow).
		ExecutePost(
			apiv1.CreateEditTag(),
			`{ "name": "Invoice", "color": "00FF00", "isPublic": true, "parentId": 3 }`,
		)

	Expect(status).Equals(http.StatusOK)
	Expect(addNewTag).IsNotNil()
	Expect(addNewTag.Name).Equals("Invoice")
	Expect(addNewTag.ParentID).Equals(3)
}

// TestUID68CreateTagHandler_InvalidParentRejected verifies an invalid parent reaches
// the action validation and yields 400 instead of being persisted.
func TestUID68CreateTagHandler_InvalidParentRejected(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		// Parent is itself a child -> depth > 2.
		q.Result = &entity.Tag{ID: 9, Name: "Invoice", Slug: "invoice", ParentID: 3}
		return nil
	})

	status, _ := mock.NewServer().
		AsUser(mock.JonSnow).
		ExecutePostAsJSON(
			apiv1.CreateEditTag(),
			`{ "name": "Nested", "color": "00FF00", "isPublic": true, "parentId": 9 }`,
		)

	Expect(status).Equals(http.StatusBadRequest)
}
