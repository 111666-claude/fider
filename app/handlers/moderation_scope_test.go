package handlers_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/getfider/fider/app/handlers"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

func TestGetModerationScopeHandler(t *testing.T) {
	RegisterT(t)

	paymentTag := &entity.Tag{ID: 10, Name: "Payment", Slug: "payment", Color: "FF0000", IsPublic: true}
	bus.AddHandler(func(ctx context.Context, q *query.GetModerationScope) error {
		Expect(q.UserID).Equals(3)
		q.Result = []*entity.Tag{paymentTag}
		return nil
	})

	status, resp := mock.NewServer().
		AsUser(mock.JonSnow).
		AddParam("userID", 3).
		Execute(handlers.GetModerationScope())

	Expect(status).Equals(http.StatusOK)
	Expect(resp.Body.String()).ContainsSubstring(`"slug":"payment"`)
}

func TestGetModerationScopeHandler_EmptyMeansTenantWide(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetModerationScope) error {
		q.Result = nil // no scope rows
		return nil
	})

	status, resp := mock.NewServer().
		AsUser(mock.JonSnow).
		AddParam("userID", 3).
		Execute(handlers.GetModerationScope())

	Expect(status).Equals(http.StatusOK)
	Expect(resp.Body.String()).ContainsSubstring(`"tags":[]`)
}

func TestSetModerationScopeHandler_Administrator(t *testing.T) {
	RegisterT(t)

	collaborator := &entity.User{ID: 3, Tenant: mock.DemoTenant, Role: enum.RoleCollaborator, Status: enum.UserActive}
	paymentTag := &entity.Tag{ID: 10, Slug: "payment"}

	bus.AddHandler(func(ctx context.Context, q *query.GetUserByID) error {
		Expect(q.UserID).Equals(3)
		q.Result = collaborator
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = paymentTag
		return nil
	})

	var saved *cmd.SetModerationScope
	bus.AddHandler(func(ctx context.Context, c *cmd.SetModerationScope) error {
		saved = c
		return nil
	})

	status, _ := mock.NewServer().
		AsUser(mock.JonSnow).
		AddParam("userID", 3).
		ExecutePostAsJSON(handlers.SetModerationScope(), `{ "tagSlugs": ["payment"] }`)

	Expect(status).Equals(http.StatusOK)
	Expect(saved).IsNotNil()
	Expect(saved.UserID).Equals(3)
	Expect(saved.TagIDs).Equals([]int{10})
}

func TestSetModerationScopeHandler_CollaboratorForbidden(t *testing.T) {
	RegisterT(t)

	mod := &entity.User{ID: 3, Tenant: mock.DemoTenant, Role: enum.RoleCollaborator, Status: enum.UserActive}

	// A collaborator must never reach the configuration endpoint, regardless of
	// what it targets: the route and action are administrator-only.
	status, _ := mock.NewServer().
		AsUser(mod).
		AddParam("userID", 4).
		ExecutePostAsJSON(handlers.SetModerationScope(), `{ "tagSlugs": ["payment"] }`)

	Expect(status).Equals(http.StatusForbidden)
}

func TestSetModerationScopeHandler_AdministratorCannotTargetSelf(t *testing.T) {
	RegisterT(t)

	// Jon Snow (ID 1) is the seeded administrator. Targeting themselves must be
	// rejected so scope configuration can never become a self-privilege path.
	bus.AddHandler(func(ctx context.Context, q *query.GetUserByID) error {
		q.Result = mock.JonSnow
		return nil
	})

	status, _ := mock.NewServer().
		AsUser(mock.JonSnow).
		AddParam("userID", mock.JonSnow.ID).
		ExecutePostAsJSON(handlers.SetModerationScope(), `{ "tagSlugs": ["payment"] }`)

	Expect(status).Equals(http.StatusForbidden)
}

func TestSetModerationScopeHandler_VisitorTargetRejected(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetUserByID) error {
		q.Result = mock.AryaStark // visitor
		return nil
	})

	status, _ := mock.NewServer().
		AsUser(mock.JonSnow).
		AddParam("userID", mock.AryaStark.ID).
		ExecutePostAsJSON(handlers.SetModerationScope(), `{ "tagSlugs": ["payment"] }`)

	Expect(status).Equals(http.StatusBadRequest)
}
