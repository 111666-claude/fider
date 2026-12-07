package apiv1_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

const (
	paymentSlug   = "payment"
	logisticsSlug = "logistics"
)

// scopedModerator is a collaborator whose scope is limited to the payment tag.
var scopedModerator = &entity.User{
	ID:                 3,
	Name:               "Sansa Stark",
	Email:              "sansa.stark@got.com",
	Tenant:             mock.DemoTenant,
	Status:             enum.UserActive,
	Role:               enum.RoleCollaborator,
	ModerationTagIDs:   []int{10},
	ModerationTagSlugs: []string{paymentSlug},
}

// registerModerationMocks wires the post/comment queries the moderation
// handlers need. postTags is the live tag set of the post under moderation, so
// a test can flip it to simulate a concurrent tag change.
func registerModerationMocks(t *testing.T, postTags []string) (post *entity.Post, comment *entity.Comment) {
	t.Helper()

	post = &entity.Post{ID: 100, Number: 1, Title: "A post", Tags: postTags, IsApproved: false}
	comment = &entity.Comment{ID: 200, IsApproved: false}

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByID) error {
		// Always return the caller's current post pointer so tag flips propagate.
		q.Result = post
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetCommentByID) error {
		q.Result = comment
		q.ResultPostID = post.ID
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.ApprovePost) error {
		c.Result = true
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.ApproveComment) error {
		c.Result = post.ID
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.DeclinePost) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.DeclineComment) error { return nil })
	return post, comment
}

// TestModerationHandler_ScopedModeratorOperationSet checks every review action
// against the payment and logistics posts: in-scope content is actionable,
// out-of-scope content is rejected with 403.
func TestModerationHandler_ScopedModeratorOperationSet(t *testing.T) {
	postTests := []struct {
		name string
		tags []string
		want int
	}{
		{"payment post is in scope", []string{paymentSlug}, http.StatusOK},
		{"logistics post is out of scope", []string{logisticsSlug}, http.StatusForbidden},
		{"untagged post is out of scope", []string{}, http.StatusForbidden},
	}

	for _, tc := range postTests {
		t.Run(tc.name+"_approve_post", func(t *testing.T) {
			RegisterT(t)
			registerModerationMocks(t, tc.tags)
			status, _ := mock.NewServer().
				AsUser(scopedModerator).
				AddParam("id", "100").
				Execute(apiv1.ApprovePost())
			Expect(status).Equals(tc.want)
		})
		t.Run(tc.name+"_decline_post", func(t *testing.T) {
			RegisterT(t)
			registerModerationMocks(t, tc.tags)
			status, _ := mock.NewServer().
				AsUser(scopedModerator).
				AddParam("id", "100").
				Execute(apiv1.DeclinePost())
			Expect(status).Equals(tc.want)
		})
		t.Run(tc.name+"_approve_comment", func(t *testing.T) {
			RegisterT(t)
			registerModerationMocks(t, tc.tags)
			status, _ := mock.NewServer().
				AsUser(scopedModerator).
				AddParam("id", "200").
				Execute(apiv1.ApproveComment())
			Expect(status).Equals(tc.want)
		})
		t.Run(tc.name+"_decline_comment", func(t *testing.T) {
			RegisterT(t)
			registerModerationMocks(t, tc.tags)
			status, _ := mock.NewServer().
				AsUser(scopedModerator).
				AddParam("id", "200").
				Execute(apiv1.DeclineComment())
			Expect(status).Equals(tc.want)
		})
	}
}

// TestModerationHandler_ScopeFlipsWithTagChange reproduces the "permissions
// change the instant a post's tags change" requirement within one moderator's
// session: the same approve action is denied while the post is logistics-only,
// then allowed once the payment tag is assigned, then denied again after it is
// removed.
func TestModerationHandler_ScopeFlipsWithTagChange(t *testing.T) {
	RegisterT(t)

	post, _ := registerModerationMocks(t, []string{logisticsSlug})

	server := func() *mock.Server { return mock.NewServer().AsUser(scopedModerator).AddParam("id", "100") }

	// Logistics-only: denied.
	status, _ := server().Execute(apiv1.ApprovePost())
	Expect(status).Equals(http.StatusForbidden)

	// Concurrent tag change: payment tag added (the post is re-read live).
	post.Tags = []string{logisticsSlug, paymentSlug}
	status, _ = server().Execute(apiv1.ApprovePost())
	Expect(status).Equals(http.StatusOK)

	// Payment tag removed: access is revoked immediately.
	post.Tags = []string{logisticsSlug}
	status, _ = server().Execute(apiv1.ApprovePost())
	Expect(status).Equals(http.StatusForbidden)
}

// TestModerationHandler_AdministratorAndUnscopedBypassScope proves the legacy
// tenant-wide behaviour is preserved for administrators and collaborators that
// have no scope row.
func TestModerationHandler_AdministratorAndUnscopedBypassScope(t *testing.T) {
	RegisterT(t)
	registerModerationMocks(t, []string{logisticsSlug})

	unscoped := &entity.User{
		ID: 4, Name: "Unscoped Mod", Tenant: mock.DemoTenant,
		Status: enum.UserActive, Role: enum.RoleCollaborator,
		// ModerationTagIDs left nil: tenant-wide moderator.
	}

	for _, user := range []*entity.User{mock.JonSnow, unscoped} {
		status, _ := mock.NewServer().
			AsUser(user).
			AddParam("id", "100").
			Execute(apiv1.ApprovePost())
		Expect(status).Equals(http.StatusOK)
	}
}
