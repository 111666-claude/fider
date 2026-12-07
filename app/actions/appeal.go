package actions

import (
	"context"
	"strings"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/validate"
)

// SubmitAppeal represents the action of a post author appealing a moderation decline
type SubmitAppeal struct {
	Number int    `route:"number"`
	Reason string `json:"reason"`

	Post *entity.Post
}

// IsAuthorized returns true if current user is authorized to perform this action
func (action *SubmitAppeal) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil
}

// Validate if current model is valid
func (action *SubmitAppeal) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	getPost := &query.GetPostByNumber{Number: action.Number}
	if err := bus.Dispatch(ctx, getPost); err != nil {
		return validate.Error(err)
	}
	action.Post = getPost.Result

	if action.Post.User.ID != user.ID {
		return validate.Failed(i18n.T(ctx, "validation.custom.appeal.notauthor"))
	}

	if action.Post.IsApproved || action.Post.Status != enum.PostDeleted || action.Post.ModerationDeclinedBy == nil {
		return validate.Failed(i18n.T(ctx, "validation.custom.appeal.notappealable"))
	}

	reason := strings.TrimSpace(action.Reason)
	if reason == "" {
		result.AddFieldFailure("reason", propertyIsRequired(ctx, "reason"))
	} else if len(reason) > 2000 {
		result.AddFieldFailure("reason", propertyMaxStringLen(ctx, "reason", 2000))
	}

	return result
}
