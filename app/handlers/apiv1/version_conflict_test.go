package apiv1_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

// The version condition is optional: clients that send `version` get a
// conditional write and a structured 409 with the current revision on conflict;
// clients that omit it keep the legacy behavior. These tests cover the HTTP
// mapping and the action -> command wiring (the SQL condition itself is covered
// by the postgres integration tests).

func TestUpdatePostHandler_VersionConflictReturns409(t *testing.T) {
	RegisterT(t)

	current := &entity.Post{
		ID: 5, Number: 5, Version: 3,
		Title: "Latest editor title", Description: "current description",
		Status: enum.PostOpen,
	}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = current
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostBySlug) error { return app.ErrNotFound })
	bus.AddHandler(func(ctx context.Context, c *cmd.UploadImages) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.SetAttachments) error { return nil })

	var got *cmd.UpdatePost
	bus.AddHandler(func(ctx context.Context, c *cmd.UpdatePost) error {
		got = c
		return entity.NewVersionConflict(current, 1)
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 5).
		ExecutePostAsJSON(apiv1.UpdatePost(), `{
			"title": "A valid edited title",
			"description": "stale editor description",
			"version": 1
		}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(q.String("code")).Equals("version_conflict")
	Expect(q.String("error")).Equals("version_conflict")
	Expect(q.String("message")).IsNotEmpty()
	Expect(string(q.Raw("retryable"))).Equals("true")
	Expect(q.Int32("expectedVersion")).Equals(1)
	Expect(q.Int32("currentVersion")).Equals(3)
	Expect(q.Int32("version")).Equals(3)
	Expect(q.String("post.title")).Equals("Latest editor title")
	Expect(q.Int32("post.version")).Equals(3)
	Expect(q.Int32("post.number")).Equals(5)

	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(1)
}

func TestUpdatePostHandler_VersionPassedThroughAndReturnsNewVersion(t *testing.T) {
	RegisterT(t)

	prefetched := &entity.Post{ID: 5, Number: 5, Version: 6, Title: "Existing valid title"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = prefetched
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostBySlug) error { return app.ErrNotFound })
	bus.AddHandler(func(ctx context.Context, c *cmd.UploadImages) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.SetAttachments) error { return nil })

	var got *cmd.UpdatePost
	bus.AddHandler(func(ctx context.Context, c *cmd.UpdatePost) error {
		got = c
		c.Result = &entity.Post{ID: 5, Number: 5, Version: 7, Title: c.Title}
		return nil
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 5).
		ExecutePostAsJSON(apiv1.UpdatePost(), `{
			"title": "Another valid title",
			"description": "fresh description",
			"version": 6
		}`)

	Expect(code).Equals(http.StatusOK)
	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(6)
	Expect(q.Int32("version")).Equals(7)
}

func TestUpdatePostHandler_WithoutVersionKeepsLegacyBehavior(t *testing.T) {
	RegisterT(t)

	prefetched := &entity.Post{ID: 5, Number: 5, Version: 2, Title: "Existing valid title"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = prefetched
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostBySlug) error { return app.ErrNotFound })
	bus.AddHandler(func(ctx context.Context, c *cmd.UploadImages) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.SetAttachments) error { return nil })

	var got *cmd.UpdatePost
	bus.AddHandler(func(ctx context.Context, c *cmd.UpdatePost) error {
		got = c
		c.Result = &entity.Post{ID: 5, Number: 5, Version: 3, Title: c.Title}
		return nil
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 5).
		ExecutePostAsJSON(apiv1.UpdatePost(), `{
			"title": "Legacy client title",
			"description": "no version field"
		}`)

	Expect(code).Equals(http.StatusOK)
	Expect(got.ExpectedVersion).IsNil()
	Expect(q.Int32("version")).Equals(3)
}

func TestSetResponseHandler_VersionConflictReturns409(t *testing.T) {
	RegisterT(t)

	current := &entity.Post{ID: 9, Number: 9, Version: 4, Status: enum.PostOpen, Title: "Status post"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = current
		return nil
	})

	var got *cmd.SetPostResponse
	bus.AddHandler(func(ctx context.Context, c *cmd.SetPostResponse) error {
		got = c
		return entity.NewVersionConflict(current, 1)
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 9).
		ExecutePostAsJSON(apiv1.SetResponse(), `{
			"status": "planned",
			"text": "Planning it now",
			"version": 1
		}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(q.String("code")).Equals("version_conflict")
	Expect(q.Int32("expectedVersion")).Equals(1)
	Expect(q.Int32("currentVersion")).Equals(4)
	Expect(q.String("post.status")).Equals("open")
	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(1)
}

func TestSetResponseDuplicateHandler_VersionConflictReturns409(t *testing.T) {
	RegisterT(t)

	current := &entity.Post{ID: 9, Number: 9, Version: 4, Status: enum.PostOpen, Title: "Duplicate target"}
	original := &entity.Post{ID: 3, Number: 3, Version: 1, Title: "Original post"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		if q.Number == 3 {
			q.Result = original
		} else {
			q.Result = current
		}
		return nil
	})

	var got *cmd.MarkPostAsDuplicate
	bus.AddHandler(func(ctx context.Context, c *cmd.MarkPostAsDuplicate) error {
		got = c
		return entity.NewVersionConflict(current, 2)
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 9).
		ExecutePostAsJSON(apiv1.SetResponse(), `{
			"status": "duplicate",
			"originalNumber": 3,
			"version": 2
		}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(q.Int32("currentVersion")).Equals(4)
	Expect(q.Int32("expectedVersion")).Equals(2)
	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(2)
	Expect(got.Original).Equals(original)
}

func TestAssignTagHandler_VersionConflictReturns409(t *testing.T) {
	RegisterT(t)

	current := &entity.Post{ID: 2, Number: 2, Version: 5}
	tag := &entity.Tag{ID: 5, Slug: "bug"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = current
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = tag
		return nil
	})

	var got *cmd.AssignTag
	bus.AddHandler(func(ctx context.Context, c *cmd.AssignTag) error {
		got = c
		return entity.NewVersionConflict(current, 2)
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("slug", tag.Slug).
		AddParam("number", current.Number).
		ExecutePostAsJSON(apiv1.AssignTag(), `{"version": 2}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(q.String("code")).Equals("version_conflict")
	Expect(q.Int32("currentVersion")).Equals(5)
	Expect(q.Int32("post.version")).Equals(5)
	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(2)
}

func TestUnassignTagHandler_VersionConflictReturns409(t *testing.T) {
	RegisterT(t)

	current := &entity.Post{ID: 2, Number: 2, Version: 6}
	tag := &entity.Tag{ID: 5, Slug: "bug"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = current
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = tag
		return nil
	})

	var got *cmd.UnassignTag
	bus.AddHandler(func(ctx context.Context, c *cmd.UnassignTag) error {
		got = c
		return entity.NewVersionConflict(current, 3)
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("slug", tag.Slug).
		AddParam("number", current.Number).
		ExecutePostAsJSON(apiv1.UnassignTag(), `{"version": 3}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(q.Int32("currentVersion")).Equals(6)
	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(3)
}

func TestDeletePostHandler_VersionConflictReturns409(t *testing.T) {
	RegisterT(t)

	current := &entity.Post{ID: 7, Number: 7, Version: 8, Status: enum.PostOpen, Title: "Delete me later"}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = current
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.PostIsReferenced) error {
		q.Result = false
		return nil
	})

	var got *cmd.SetPostResponse
	bus.AddHandler(func(ctx context.Context, c *cmd.SetPostResponse) error {
		got = c
		return entity.NewVersionConflict(current, 4)
	})

	code, q := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 7).
		ExecutePostAsJSON(apiv1.DeletePost(), `{"text": "gone", "version": 4}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(q.String("code")).Equals("version_conflict")
	Expect(q.Int32("expectedVersion")).Equals(4)
	Expect(q.Int32("currentVersion")).Equals(8)
	Expect(got.ExpectedVersion).IsNotNil()
	Expect(*got.ExpectedVersion).Equals(4)
	Expect(got.Status).Equals(enum.PostDeleted)
}
