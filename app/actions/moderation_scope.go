package actions

import (
	"context"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
)

// canModeratePost centralises the tag-scope check used by every content
// moderation action (review, edit, status change, tag assignment).
//
// Administrators and collaborators without a scope keep tenant-wide access.
// A scoped collaborator is authorised only when the post currently carries at
// least one tag inside their scope. The post's tags are read live on every
// call, so changing a post's tags changes the answer immediately, even for
// requests that run concurrently with the tag edit.
//
// A post whose tags cannot be loaded fails closed (deny).
func canModeratePost(ctx context.Context, user *entity.User, post *entity.Post) bool {
	if user == nil || post == nil || !user.IsCollaborator() {
		return false
	}
	if user.IsAdministrator() || !user.HasModerationScope() {
		return true
	}
	return user.CanModeratePost(post)
}

// postFromNumber loads a post together with its current tags. Used by actions
// that only receive a post number from the route and must evaluate the scope.
func postFromNumber(ctx context.Context, number int) (*entity.Post, error) {
	getPost := &query.GetPostByNumber{Number: number}
	if err := bus.Dispatch(ctx, getPost); err != nil {
		return nil, err
	}
	return getPost.Result, nil
}
