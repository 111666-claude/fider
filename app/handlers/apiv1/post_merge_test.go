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

// registerMergeQueries wires the shared GetPostByNumber mock used by the
// action's target lookup and the handler's source lookup.
func registerMergePostQueries(sourceNumber, targetNumber int) {
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		switch q.Number {
		case sourceNumber:
			q.Result = &entity.Post{
				ID:     100 + sourceNumber,
				Number: sourceNumber,
				Title:  "Old duplicate post",
				Slug:   "old-duplicate-post",
				Status: enum.PostDuplicate,
				MergedInto: &entity.OriginalPost{
					Number: targetNumber,
					Title:  "Main post",
					Slug:   "main-post",
					Status: enum.PostOpen,
				},
			}
		case targetNumber:
			q.Result = &entity.Post{
				ID:     200 + targetNumber,
				Number: targetNumber,
				Title:  "Main post",
				Slug:   "main-post",
				Status: enum.PostOpen,
			}
		default:
			return app.ErrNotFound
		}
		return nil
	})
}

func TestMergePostsHandler_Success(t *testing.T) {
	RegisterT(t)
	registerMergePostQueries(2, 1)

	var merged *cmd.MergePosts
	bus.AddHandler(func(ctx context.Context, c *cmd.MergePosts) error {
		merged = c
		c.CommentsMoved = 4
		c.SourceVotesRemoved = 3
		c.TargetVotesAdded = 0
		return nil
	})

	code, json := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 2).
		ExecutePostAsJSON(apiv1.MergePosts(), `{"targetNumber": 1}`)

	Expect(code).Equals(http.StatusOK)
	Expect(merged).IsNotNil()
	Expect(merged.Source.Number).Equals(2)
	Expect(merged.Target.Number).Equals(1)
	Expect(json.Int32("targetNumber")).Equals(1)
	Expect(json.String("redirect")).Equals("/posts/1/main-post")
	Expect(json.Int32("commentsMoved")).Equals(4)
	Expect(json.Int32("votesRemoved")).Equals(3)
}

func TestMergePostsHandler_ForbiddenForVisitor(t *testing.T) {
	RegisterT(t)
	registerMergePostQueries(2, 1)

	mergeCalled := false
	bus.AddHandler(func(ctx context.Context, c *cmd.MergePosts) error {
		mergeCalled = true
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 2).
		ExecutePost(apiv1.MergePosts(), `{"targetNumber": 1}`)

	Expect(code).Equals(http.StatusForbidden)
	Expect(mergeCalled).IsFalse()
}

func TestMergePostsHandler_SelfMergeRejected(t *testing.T) {
	RegisterT(t)
	registerMergePostQueries(2, 2)

	bus.AddHandler(func(ctx context.Context, c *cmd.MergePosts) error {
		t.Fatal("merge command must not be dispatched for a self merge")
		return nil
	})

	code, json := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 2).
		ExecutePostAsJSON(apiv1.MergePosts(), `{"targetNumber": 2}`)

	Expect(code).Equals(http.StatusBadRequest)
	Expect(json.String("errors[0].field")).Equals("targetNumber")
}

func TestMergePostsHandler_TargetNotFound(t *testing.T) {
	RegisterT(t)
	// Only the source (route number 2) exists; target 9 is missing.
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		if q.Number == 2 {
			q.Result = &entity.Post{ID: 2, Number: 2, Title: "Old", Slug: "old", Status: enum.PostDuplicate}
			return nil
		}
		return app.ErrNotFound
	})

	code, json := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 2).
		ExecutePostAsJSON(apiv1.MergePosts(), `{"targetNumber": 9}`)

	Expect(code).Equals(http.StatusBadRequest)
	Expect(json.String("errors[0].field")).Equals("targetNumber")
}

func TestMergePostsHandler_AlreadyMergedConflict(t *testing.T) {
	RegisterT(t)
	registerMergePostQueries(2, 1)

	bus.AddHandler(func(ctx context.Context, c *cmd.MergePosts) error {
		return app.ErrPostAlreadyMerged
	})

	code, json := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 2).
		ExecutePostAsJSON(apiv1.MergePosts(), `{"targetNumber": 1}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(json.String("errors[0].field")).Equals("number")
	Expect(json.String("errors[0].message")).ContainsSubstring("already been merged")
}

func TestMergePostsHandler_CycleConflict(t *testing.T) {
	RegisterT(t)
	registerMergePostQueries(1, 2)

	bus.AddHandler(func(ctx context.Context, c *cmd.MergePosts) error {
		return app.ErrMergeCycle
	})

	code, json := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 1).
		ExecutePostAsJSON(apiv1.MergePosts(), `{"targetNumber": 2}`)

	Expect(code).Equals(http.StatusConflict)
	Expect(json.String("errors[0].field")).Equals("targetNumber")
	Expect(json.String("errors[0].message")).ContainsSubstring("circular")
}
