package actions_test

import (
	"context"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

// TestMergePosts_IsAuthorized ensures the merge is moderator-only: visitors
// are rejected while collaborators and administrators (the staff/moderator
// roles) are allowed.
func TestMergePosts_IsAuthorized(t *testing.T) {
	RegisterT(t)

	collaborator := &entity.User{ID: 3, Name: "Moderator", Role: enum.RoleCollaborator}

	cases := []struct {
		name string
		user *entity.User
		want bool
	}{
		{"anonymous", nil, false},
		{"visitor", mock.AryaStark, false},
		{"collaborator", collaborator, true},
		{"administrator", mock.JonSnow, true},
	}

	for _, tc := range cases {
		action := &actions.MergePosts{Number: 2, TargetNumber: 1}
		Expect(action.IsAuthorized(context.Background(), tc.user)).Equals(tc.want)
	}
}

func TestMergePosts_Validate(t *testing.T) {
	RegisterT(t)

	// Missing target number.
	missing := &actions.MergePosts{Number: 2}
	ExpectFailed(missing.Validate(context.Background(), mock.JonSnow), "targetNumber")

	// Self merge is rejected before any target lookup.
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		t.Fatal("GetPostByNumber must not be dispatched for a self merge")
		return nil
	})
	self := &actions.MergePosts{Number: 2, TargetNumber: 2}
	ExpectFailed(self.Validate(context.Background(), mock.JonSnow), "targetNumber")

	// Target that does not exist.
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		return app.ErrNotFound
	})
	notFound := &actions.MergePosts{Number: 2, TargetNumber: 9}
	ExpectFailed(notFound.Validate(context.Background(), mock.JonSnow), "targetNumber")

	// Valid request loads and carries the target post.
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 101, Number: q.Number, Title: "Main", Slug: "main"}
		return nil
	})
	valid := &actions.MergePosts{Number: 2, TargetNumber: 1}
	ExpectSuccess(valid.Validate(context.Background(), mock.JonSnow))
	Expect(valid.Target).IsNotNil()
	Expect(valid.Target.Number).Equals(1)
}
