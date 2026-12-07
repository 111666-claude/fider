package apiv1

import (
	"fmt"
	"net/http"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/validate"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/tasks"
)

// MergePosts merges the post identified by the route number (the old/duplicate
// post) into the main post given by targetNumber. Moderators only; the action
// itself enforces the role. The merge is transactional in the store, so a
// rejected or failed merge leaves both posts untouched.
func MergePosts() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.MergePosts)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		getSource := &query.GetPostByNumber{Number: action.Number}
		if err := bus.Dispatch(c, getSource); err != nil {
			return c.Failure(err)
		}
		source := getSource.Result
		prevStatus := source.Status

		command := &cmd.MergePosts{
			Source: source,
			Target: action.Target,
		}
		if err := bus.Dispatch(c, command); err != nil {
			return handleMergeError(c, err)
		}

		// Exactly one notification round per successful merge; rejected merges
		// never reach this point and therefore notify nobody.
		c.Enqueue(tasks.NotifyAboutPostMerged(command.Source, command.Target, c.User(), prevStatus))

		return c.Ok(web.Map{
			"sourceNumber":  command.Source.Number,
			"targetNumber":  command.Target.Number,
			"targetSlug":    command.Target.Slug,
			"redirect":      fmt.Sprintf("/posts/%d/%s", command.Target.Number, command.Target.Slug),
			"commentsMoved": command.CommentsMoved,
			"votesRemoved":  command.SourceVotesRemoved,
			"votesAdded":    command.TargetVotesAdded,
		})
	}
}

// handleMergeError translates the store's merge rejection sentinels into
// client-facing 4xx validation-style responses. Any other error is handled by
// c.Failure, which rolls the request transaction back.
func handleMergeError(c *web.Context, err error) error {
	cause := errors.Cause(err)

	var field, messageKey string
	var status int

	switch cause {
	case app.ErrMergeSelf:
		status = http.StatusBadRequest
		field = "targetNumber"
		messageKey = "validation.custom.selfmerge"
	case app.ErrPostAlreadyMerged:
		status = http.StatusConflict
		field = "number"
		messageKey = "validation.custom.postalreadymerged"
	case app.ErrMergeCycle:
		status = http.StatusConflict
		field = "targetNumber"
		messageKey = "validation.custom.mergecycle"
	case app.ErrPostNotMergeable:
		status = http.StatusBadRequest
		field = "number"
		messageKey = "validation.custom.postnotmergeable"
	default:
		return c.Failure(err)
	}

	return c.JSON(status, web.Map{
		"errors": []validate.ErrorItem{{
			Field:   field,
			Message: i18n.T(c, messageKey),
		}},
	})
}
