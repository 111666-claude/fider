package actions_test

import (
	"context"
	"testing"

	"github.com/getfider/fider/app"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"

	"github.com/getfider/fider/app/actions"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/rand"
)

func TestCreateEditTag_InvalidName(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = &entity.Tag{Slug: "feature-request", Name: "Feature Request", Color: "000000"}
		return nil
	})

	for _, name := range []string{
		"",
		"Feature Request",
		rand.String(31),
	} {
		action := &actions.CreateEditTag{Name: name, Color: "FFFFFF"}
		result := action.Validate(context.Background(), nil)
		ExpectFailed(result, "name")
	}
}

func TestCreateEditTag_InvalidColor(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		return app.ErrNotFound
	})

	for _, color := range []string{
		"",
		"ABC",
		"PPPOOO",
		"FFF",
		"000000X",
	} {
		action := &actions.CreateEditTag{Name: "Bug", Color: color}
		result := action.Validate(context.Background(), nil)
		ExpectFailed(result, "color")
	}
}

func TestCreateEditTag_ValidInput(t *testing.T) {
	RegisterT(t)

	tag := &entity.Tag{Slug: "to-discuss", Name: "To Discuss", Color: "000000"}
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		if q.Slug == tag.Slug {
			q.Result = tag
			return nil
		} else {
			q.Result = nil
			return app.ErrNotFound
		}
	})

	action := &actions.CreateEditTag{Name: "Bug", Color: "FF0000"}
	result := action.Validate(context.Background(), nil)
	ExpectSuccess(result)
	Expect(action.Tag).IsNil()

	action = &actions.CreateEditTag{Name: "New Name", Slug: "to-discuss", Color: "FF0000"}
	result = action.Validate(context.Background(), nil)
	ExpectSuccess(result)
	Expect(action.Tag).Equals(tag)
}

func registerTagSlugNotFoundHandler() {
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		return app.ErrNotFound
	})
}

func TestCreateEditTag_ValidParent(t *testing.T) {
	RegisterT(t)
	registerTagSlugNotFoundHandler()

	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		q.Result = &entity.Tag{ID: 7, Name: "Payment", Slug: "payment", ParentID: 0}
		return nil
	})

	action := &actions.CreateEditTag{Name: "Invoice", Color: "FF0000", ParentID: 7}
	result := action.Validate(context.Background(), nil)
	ExpectSuccess(result)
}

func TestCreateEditTag_SelfParentRejected(t *testing.T) {
	RegisterT(t)

	// The edited tag is id 5 (slug "payment"); the duplicate-name lookup uses
	// the same slug and must resolve to the same tag so the name check passes.
	existing := &entity.Tag{ID: 5, Name: "Payment", Slug: "payment", ParentID: 0}
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		if q.Slug == existing.Slug {
			q.Result = existing
			return nil
		}
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		q.Result = existing
		return nil
	})

	action := &actions.CreateEditTag{Slug: "payment", Name: "Payment", Color: "FF0000", ParentID: 5}
	result := action.Validate(context.Background(), nil)
	ExpectFailed(result, "parentId")
}

func TestCreateEditTag_ParentMustBeTopLevel(t *testing.T) {
	RegisterT(t)
	registerTagSlugNotFoundHandler()

	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		// Parent id 9 is itself a child of tag 3 -> depth would be 3.
		q.Result = &entity.Tag{ID: 9, Name: "Invoice", Slug: "invoice", ParentID: 3}
		return nil
	})

	action := &actions.CreateEditTag{Name: "Nested", Color: "FF0000", ParentID: 9}
	result := action.Validate(context.Background(), nil)
	ExpectFailed(result, "parentId")
}

func TestCreateEditTag_CrossTenantOrMissingParentRejected(t *testing.T) {
	RegisterT(t)
	registerTagSlugNotFoundHandler()

	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		return app.ErrNotFound
	})

	action := &actions.CreateEditTag{Name: "Orphan", Color: "FF0000", ParentID: 4242}
	result := action.Validate(context.Background(), nil)
	ExpectFailed(result, "parentId")
}

func TestCreateEditTag_ParentWithChildrenCannotBeReparented(t *testing.T) {
	RegisterT(t)

	edited := &entity.Tag{ID: 4, Name: "Payment", Slug: "payment", ParentID: 0}
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		if q.Slug == edited.Slug {
			q.Result = edited
			return nil
		}
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagByID) error {
		q.Result = &entity.Tag{ID: 6, Name: "Billing", Slug: "billing", ParentID: 0}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.CountChildTags) error {
		Expect(q.ParentID).Equals(4)
		q.Result = 2
		return nil
	})

	action := &actions.CreateEditTag{Slug: "payment", Name: "Payment", Color: "FF0000", ParentID: 6}
	result := action.Validate(context.Background(), nil)
	ExpectFailed(result, "parentId")
}

func TestCreateEditTag_NoParentSkipsHierarchyChecks(t *testing.T) {
	RegisterT(t)
	registerTagSlugNotFoundHandler()

	// No GetTagByID / CountChildTags handlers are registered; ParentID=0 must
	// not dispatch them.
	action := &actions.CreateEditTag{Name: "Flat Tag", Color: "FF0000"}
	result := action.Validate(context.Background(), nil)
	ExpectSuccess(result)
}
