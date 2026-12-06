package actions

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/clock"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/validate"
)

// minScheduleLeadTime is how far in the future a scheduled change must be. It keeps a
// request whose execute_at is in the past (or within the same cron tick) from racing
// the scheduler before the API response is even returned.
const minScheduleLeadTime = time.Minute

// ScheduleStatusChange is the user input for creating a one-time scheduled status change.
type ScheduleStatusChange struct {
	Number    int    `route:"number"`
	Status    string `json:"status"`
	Text      string `json:"text"`
	ExecuteAt string `json:"executeAt"`
	Replace   bool   `json:"replace"`

	TargetStatus enum.PostStatus
	ExecuteTime  time.Time
	Post         *entity.Post
}

// OnPreExecute resolves the post so authorization and validation share one lookup.
func (action *ScheduleStatusChange) OnPreExecute(ctx context.Context) error {
	getPost := &query.GetPostByNumber{Number: action.Number}
	if err := bus.Dispatch(ctx, getPost); err != nil {
		return err
	}
	action.Post = getPost.Result
	return nil
}

// IsAuthorized returns true if current user is authorized to perform this action
func (action *ScheduleStatusChange) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil && user.IsCollaborator()
}

// Validate if current model is valid
func (action *ScheduleStatusChange) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	target, ok := enum.ParsePostStatus(action.Status)
	if !ok {
		result.AddFieldFailure("status", propertyIsInvalid(ctx, "status"))
	} else if target == enum.PostDuplicate || target == enum.PostDeleted {
		// Duplicates need an original post and deleted is an admin-only destructive action;
		// neither is supported through the scheduler.
		result.AddFieldFailure("status", propertyIsInvalid(ctx, "status"))
	} else {
		action.TargetStatus = target
	}

	if action.ExecuteAt == "" {
		result.AddFieldFailure("executeAt", propertyIsRequired(ctx, "executeAt"))
	} else {
		executeTime, err := time.Parse(time.RFC3339, action.ExecuteAt)
		if err != nil {
			result.AddFieldFailure("executeAt", propertyIsInvalid(ctx, "executeAt"))
		} else if executeTime.Sub(clock.Now()) < minScheduleLeadTime {
			result.AddFieldFailure("executeAt", i18n.T(ctx, "validation.custom.scheduledateinfuture"))
		} else {
			action.ExecuteTime = executeTime.UTC()
		}
	}

	if action.Post != nil && action.Post.Status == action.TargetStatus && len(result.Errors) == 0 {
		result.AddFieldFailure("status", i18n.T(ctx, "validation.custom.schedulestatusdifferent"))
	}

	return result
}

// CancelScheduledStatusChange cancels a pending scheduled status change.
type CancelScheduledStatusChange struct {
	Number     int `route:"number"`
	ScheduleID int `route:"scheduleId"`

	Post *entity.Post
}

// OnPreExecute resolves the post.
func (action *CancelScheduledStatusChange) OnPreExecute(ctx context.Context) error {
	getPost := &query.GetPostByNumber{Number: action.Number}
	if err := bus.Dispatch(ctx, getPost); err != nil {
		return err
	}
	action.Post = getPost.Result
	return nil
}

// IsAuthorized returns true if current user is authorized to perform this action
func (action *CancelScheduledStatusChange) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil && user.IsCollaborator()
}

// Validate if current model is valid
func (action *CancelScheduledStatusChange) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()
	if action.ScheduleID <= 0 {
		result.AddFieldFailure("scheduleId", propertyIsInvalid(ctx, "scheduleId"))
	}
	return result
}
