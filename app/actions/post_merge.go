package actions

import (
	"context"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/validate"
)

// MergePosts is the moderator-only "merge into main post" action.
// The route number is the post being merged away (the old/duplicate post);
// TargetNumber is the main post that receives its votes and comments.
type MergePosts struct {
	Number       int `route:"number"`
	TargetNumber int `json:"targetNumber"`
	Target       *entity.Post
}

// IsAuthorized restricts the merge to collaborators and administrators,
// i.e. the site moderators/staff.
func (action *MergePosts) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil && user.IsCollaborator()
}

// Validate checks the request shape and that the target main post exists.
// The deeper merge rules (already merged, cycles) are enforced atomically by
// the merge store and reported as conflict errors by the handler.
func (action *MergePosts) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	if action.TargetNumber == 0 {
		result.AddFieldFailure("targetNumber", propertyIsRequired(ctx, "targetNumber"))
		return result
	}

	if action.TargetNumber == action.Number {
		result.AddFieldFailure("targetNumber", i18n.T(ctx, "validation.custom.selfmerge"))
		return result
	}

	getTarget := &query.GetPostByNumber{Number: action.TargetNumber}
	if err := bus.Dispatch(ctx, getTarget); err != nil {
		if errors.Cause(err) == app.ErrNotFound {
			result.AddFieldFailure("targetNumber", i18n.T(ctx, "validation.custom.mergetargetnotfound"))
		} else {
			return validate.Error(err)
		}
		return result
	}

	action.Target = getTarget.Result
	return result
}
