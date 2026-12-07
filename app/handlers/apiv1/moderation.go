package apiv1

import (
	"errors"
	"strconv"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/tasks"
)

// errModerationScopeDenied signals that a tag-scoped collaborator tried to
// moderate content outside their scope. Handlers translate it to HTTP 403.
var errModerationScopeDenied = errors.New("moderation denied by tag scope")

// authorizePostModeration loads the post and enforces the caller's tag scope.
// It returns the post when the collaborator may moderate it, nil otherwise.
// Administrators and unscoped collaborators always pass.
func authorizePostModeration(c *web.Context, postID int) (*entity.Post, error) {
	getPost := &query.GetPostByID{PostID: postID}
	if err := bus.Dispatch(c, getPost); err != nil {
		return nil, err
	}
	if !c.User().CanModeratePost(getPost.Result) {
		return nil, errModerationScopeDenied
	}
	return getPost.Result, nil
}

// authorizeCommentModeration resolves the comment's parent post and enforces
// the caller's tag scope against that post's current tags.
func authorizeCommentModeration(c *web.Context, commentID int) (*entity.Post, *entity.Comment, error) {
	getComment := &query.GetCommentByID{CommentID: commentID}
	if err := bus.Dispatch(c, getComment); err != nil {
		return nil, nil, err
	}
	getPost := &query.GetPostByID{PostID: getComment.ResultPostID}
	if err := bus.Dispatch(c, getPost); err != nil {
		return nil, nil, err
	}
	if !c.User().CanModeratePost(getPost.Result) {
		return nil, nil, errModerationScopeDenied
	}
	return getPost.Result, getComment.Result, nil
}

// ApprovePost approves a post
func ApprovePost() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		if _, err := authorizePostModeration(c, postID); err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		if err := approvePost(c, postID); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// DeclinePost declines (deletes) a post
func DeclinePost() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		if _, err := authorizePostModeration(c, postID); err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		if err := bus.Dispatch(c, &cmd.DeclinePost{PostID: postID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// ApproveComment approves a comment
func ApproveComment() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		if _, _, err := authorizeCommentModeration(c, commentID); err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		if err := approveComment(c, commentID); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// DeclineComment declines (deletes) a comment
func DeclineComment() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		if _, _, err := authorizeCommentModeration(c, commentID); err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		if err := bus.Dispatch(c, &cmd.DeclineComment{CommentID: commentID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// DeclinePostAndBlock declines (deletes) a post and blocks the user
func DeclinePostAndBlock() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		post, err := authorizePostModeration(c, postID)
		if err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		err = bus.Dispatch(c, &cmd.BlockUser{UserID: post.User.ID})
		if err != nil {
			return c.Failure(err)
		}

		err = bus.Dispatch(c, &cmd.DeclinePost{PostID: postID})
		if err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// DeclineCommentAndBlock declines (deletes) a comment and blocks the user
func DeclineCommentAndBlock() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		_, comment, err := authorizeCommentModeration(c, commentID)
		if err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		err = bus.Dispatch(c, &cmd.BlockUser{UserID: comment.User.ID})
		if err != nil {
			return c.Failure(err)
		}

		err = bus.Dispatch(c, &cmd.DeclineComment{CommentID: commentID})
		if err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// ApprovePostAndVerify approves a post and trusts the user
func ApprovePostAndVerify() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		post, err := authorizePostModeration(c, postID)
		if err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		if err := approvePost(c, postID); err != nil {
			return c.Failure(err)
		}

		if err := bus.Dispatch(c, &cmd.TrustUser{UserID: post.User.ID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// ApproveCommentAndVerify approves a comment and trusts the user
func ApproveCommentAndVerify() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		_, comment, err := authorizeCommentModeration(c, commentID)
		if err != nil {
			if err == errModerationScopeDenied {
				return c.Forbidden()
			}
			return c.Failure(err)
		}

		if err := approveComment(c, commentID); err != nil {
			return c.Failure(err)
		}

		if err := bus.Dispatch(c, &cmd.TrustUser{UserID: comment.User.ID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// approvePost approves a pending post and notifies the subscribers that were held back while it was pending
func approvePost(c *web.Context, postID int) error {
	approve := &cmd.ApprovePost{PostID: postID}
	if err := bus.Dispatch(c, approve); err != nil || !approve.Result {
		return err
	}

	getPost := &query.GetPostByID{PostID: postID}
	if err := bus.Dispatch(c, getPost); err != nil {
		return err
	}

	c.Enqueue(tasks.NotifyAboutApprovedPost(getPost.Result, c.User().ID))
	return nil
}

// approveComment approves a pending comment and notifies the subscribers that were held back while it was pending
func approveComment(c *web.Context, commentID int) error {
	approve := &cmd.ApproveComment{CommentID: commentID}
	if err := bus.Dispatch(c, approve); err != nil || approve.Result == 0 {
		return err
	}

	getPost := &query.GetPostByID{PostID: approve.Result}
	getComment := &query.GetCommentByID{CommentID: commentID}
	if err := bus.Dispatch(c, getPost, getComment); err != nil {
		return err
	}

	// A comment on a still-pending post stays staff-only
	if getPost.Result.IsApproved {
		c.Enqueue(tasks.NotifyAboutApprovedComment(getComment.Result, getPost.Result, c.User().ID))
	}
	return nil
}
