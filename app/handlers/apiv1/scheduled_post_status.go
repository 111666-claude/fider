package apiv1

import (
	"net/http"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
)

// ScheduleStatusChange stores a one-time scheduled status change for a post.
func ScheduleStatusChange() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.ScheduleStatusChange)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		var scheduleCmd bus.Msg
		if action.Replace {
			scheduleCmd = &cmd.ReplaceScheduledPostStatusChange{
				Post:         action.Post,
				TargetStatus: action.TargetStatus,
				ResponseText: action.Text,
				ExecuteAt:    action.ExecuteTime,
				RequestedBy:  c.User(),
			}
		} else {
			scheduleCmd = &cmd.SchedulePostStatusChange{
				Post:         action.Post,
				TargetStatus: action.TargetStatus,
				ResponseText: action.Text,
				ExecuteAt:    action.ExecuteTime,
				RequestedBy:  c.User(),
			}
		}

		if err := bus.Dispatch(c, scheduleCmd); err != nil {
			if errors.Cause(err) == app.ErrConflict {
				return c.JSON(http.StatusConflict, web.Map{
					"errors": []web.Map{{
						"field":   "post",
						"message": "This post already has a pending scheduled status change. Cancel it or send the request with replace=true.",
					}},
				})
			}
			return c.Failure(err)
		}

		var result *entity.ScheduledPostStatus
		switch v := scheduleCmd.(type) {
		case *cmd.SchedulePostStatusChange:
			result = v.Result
		case *cmd.ReplaceScheduledPostStatusChange:
			result = v.Result
		}
		return c.Ok(result)
	}
}

// CancelScheduledStatusChange cancels a pending scheduled status change.
func CancelScheduledStatusChange() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.CancelScheduledStatusChange)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		// Verify the schedule belongs to this post and tenant before cancelling.
		getSchedule := &query.GetScheduledPostStatusByID{
			ScheduleID: action.ScheduleID,
			TenantID:   c.Tenant().ID,
		}
		if err := bus.Dispatch(c, getSchedule); err != nil {
			return c.Failure(err)
		}
		if getSchedule.Result.PostID != action.Post.ID {
			return c.NotFound()
		}

		err := bus.Dispatch(c, &cmd.CancelScheduledPostStatus{
			ScheduleID:  action.ScheduleID,
			TenantID:    c.Tenant().ID,
			CancelledBy: c.User(),
		})
		if err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				return c.NotFound()
			}
			return c.Failure(err)
		}
		return c.Ok(web.Map{})
	}
}

// GetScheduledStatusChanges lists schedules for a post (or the whole tenant).
func GetScheduledStatusChanges() web.HandlerFunc {
	return func(c *web.Context) error {
		list := &query.ListScheduledPostStatuses{
			TenantID: c.Tenant().ID,
		}
		if number, err := c.ParamAsInt("number"); err == nil {
			getPost := &query.GetPostByNumber{Number: number}
			if err := bus.Dispatch(c, getPost); err != nil {
				return c.Failure(err)
			}
			list.PostID = getPost.Result.ID
		}

		if err := bus.Dispatch(c, list); err != nil {
			return c.Failure(err)
		}
		return c.Ok(list.Result)
	}
}
