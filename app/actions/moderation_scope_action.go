package actions

import (
	"context"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/validate"
)

// SetModerationScope is the administrator action that replaces a
// collaborator's tag-scoped moderation permissions.
type SetModerationScope struct {
	UserID   int      `route:"userID"`
	TagSlugs []string `json:"tagSlugs"`

	TagIDs []int `json:"-"`
}

// IsAuthorized keeps scope configuration administrator-only. An administrator
// can never edit their own scope: they have none, and allowing self-targeting
// would give them a write path onto a table that must only ever constrain
// collaborators, never widen an administrator's own (already full) access.
func (action *SetModerationScope) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil && user.IsAdministrator() && user.ID != action.UserID
}

// Validate checks the target is a collaborator of this tenant and every slug
// resolves to a tag of the same tenant.
func (action *SetModerationScope) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	target := &query.GetUserByID{UserID: action.UserID, TenantID: user.Tenant.ID}
	if err := bus.Dispatch(ctx, target); err != nil {
		result.AddFieldFailure("userID", "User not found.")
		return result
	}
	if target.Result.Tenant.ID != user.Tenant.ID {
		result.AddFieldFailure("userID", "User not found.")
		return result
	}
	if target.Result.Role != enum.RoleCollaborator {
		result.AddFieldFailure("userID", i18n.T(ctx, "validation.custom.invalidmoderationscopetarget"))
		return result
	}

	seen := map[string]bool{}
	action.TagIDs = make([]int, 0, len(action.TagSlugs))
	for _, slug := range action.TagSlugs {
		if seen[slug] {
			continue
		}
		seen[slug] = true

		getTag := &query.GetTagBySlug{Slug: slug}
		if err := bus.Dispatch(ctx, getTag); err != nil {
			result.AddFieldFailure("tagSlugs", i18n.T(ctx, "validation.custom.invalidtag"))
			return result
		}
		action.TagIDs = append(action.TagIDs, getTag.Result.ID)
	}

	return result
}

// ToCommand builds the persistence command from the validated action.
func (action *SetModerationScope) ToCommand() *cmd.SetModerationScope {
	return &cmd.SetModerationScope{
		UserID: action.UserID,
		TagIDs: action.TagIDs,
	}
}
