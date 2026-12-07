package handlers_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/getfider/fider/app/handlers"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

// TestDetailsHandler_RedirectMergedPost verifies that an old link to a post
// that was merged into a main post returns a permanent redirect to the main
// post's canonical URL, before any page data is loaded.
func TestDetailsHandler_RedirectMergedPost(t *testing.T) {
	RegisterT(t)

	mergedPost := &entity.Post{
		ID:     3,
		Number: 3,
		Title:  "Old duplicate request",
		Slug:   "old-duplicate-request",
		Status: enum.PostDuplicate,
		MergedInto: &entity.OriginalPost{
			Number: 7,
			Title:  "Main request",
			Slug:   "main-request",
			Status: enum.PostOpen,
		},
	}

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = mergedPost
		return nil
	})

	code, response := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 3).
		AddParam("slug", "old-duplicate-request").
		Execute(handlers.PostDetails())

	Expect(code).Equals(http.StatusMovedPermanently)
	Expect(response.Header().Get("Location")).Equals("/posts/7/main-request")
}

// TestDetailsHandler_RedirectMergedPostWithoutSlug covers the /posts/:number
// form of the old link: the merge redirect must point straight at the main
// post instead of first canonicalizing the old slug.
func TestDetailsHandler_RedirectMergedPostWithoutSlug(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{
			ID:     4,
			Number: 4,
			Title:  "Another old post",
			Slug:   "another-old-post",
			Status: enum.PostDuplicate,
			MergedInto: &entity.OriginalPost{
				Number: 8,
				Title:  "The main one",
				Slug:   "the-main-one",
				Status: enum.PostOpen,
			},
		}
		return nil
	})

	code, response := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 4).
		Execute(handlers.PostDetails())

	Expect(code).Equals(http.StatusMovedPermanently)
	Expect(response.Header().Get("Location")).Equals("/posts/8/the-main-one")
}
