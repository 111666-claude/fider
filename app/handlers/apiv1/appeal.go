package apiv1

import (
	"strconv"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/tasks"
)

// SubmitAppeal files an appeal against the moderation decline of a post
func SubmitAppeal() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.SubmitAppeal)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		submit := &cmd.SubmitAppeal{Post: action.Post, Reason: action.Reason}
		if err := bus.Dispatch(c, submit); err != nil {
			return c.Failure(err)
		}

		c.Enqueue(tasks.NotifyAboutNewAppeal(submit.Result, action.Post))

		return c.Ok(submit.Result)
	}
}

// WithdrawAppeal cancels the author's pending appeal on a post
func WithdrawAppeal() web.HandlerFunc {
	return func(c *web.Context) error {
		number, err := c.ParamAsInt("number")
		if err != nil {
			return c.NotFound()
		}

		getPost := &query.GetPostByNumber{Number: number}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		withdraw := &cmd.WithdrawAppeal{PostID: getPost.Result.ID}
		if err := bus.Dispatch(c, withdraw); err != nil {
			return c.Failure(err)
		}
		if !withdraw.Result {
			return c.NotFound()
		}

		return c.Ok(web.Map{})
	}
}

// GetAppeal returns the appeal filed for a post, visible to its author and to staff
func GetAppeal() web.HandlerFunc {
	return func(c *web.Context) error {
		number, err := c.ParamAsInt("number")
		if err != nil {
			return c.NotFound()
		}

		getPost := &query.GetPostByNumber{Number: number}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		user := c.User()
		if getPost.Result.User.ID != user.ID && !user.IsCollaborator() {
			return c.Forbidden()
		}

		getAppeal := &query.GetAppealByPost{PostID: getPost.Result.ID}
		if err := bus.Dispatch(c, getAppeal); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{
			"appeal": getAppeal.Result,
		})
	}
}

// ResolveAppeal rules on a pending appeal. A different staff member than the one
// who declined the post must rule. Of two concurrent rulings only one is accepted.
func ResolveAppeal() web.HandlerFunc {
	return func(c *web.Context) error {
		appealID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid appeal ID"})
		}

		getAppeal := &query.GetAppealByID{AppealID: appealID}
		if err := bus.Dispatch(c, getAppeal); err != nil {
			return c.Failure(err)
		}
		appeal := getAppeal.Result

		if appeal.Status != enum.AppealPending {
			return c.Failure(errors.Wrap(app.ErrConflict, "appeal %d is already resolved", appealID))
		}

		// The moderator who declined the post cannot rule on the appeal
		if appeal.DeclinedBy != nil && appeal.DeclinedBy.ID == c.User().ID {
			return c.Forbidden()
		}

		type resolveRequest struct {
			Approve bool `json:"approve"`
		}
		input := new(resolveRequest)
		if err := c.Bind(input); err != nil {
			return c.BadRequest(web.Map{"error": "Invalid request body"})
		}

		resolve := &cmd.ResolveAppeal{AppealID: appealID, Approve: input.Approve}
		if err := bus.Dispatch(c, resolve); err != nil {
			return c.Failure(err)
		}
		if !resolve.Result {
			// Another ruling landed first
			return c.Failure(errors.Wrap(app.ErrConflict, "appeal %d is already resolved", appealID))
		}

		getPost := &query.GetPostByID{PostID: appeal.PostID}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}
		post := getPost.Result

		if input.Approve {
			if err := bus.Dispatch(c, &cmd.RestoreDeclinedPost{PostID: appeal.PostID}); err != nil {
				return c.Failure(err)
			}
			post.IsApproved = true
			post.Status = enum.PostOpen
			appeal.Status = enum.AppealApproved
			c.Enqueue(tasks.NotifyAboutApprovedPost(post, c.User().ID))
		} else {
			appeal.Status = enum.AppealUpheld
		}

		c.Enqueue(tasks.NotifyAboutAppealResolved(appeal, post))

		return c.Ok(web.Map{})
	}
}
