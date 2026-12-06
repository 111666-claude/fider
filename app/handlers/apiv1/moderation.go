package apiv1

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/tasks"
)

// moderationDecisionRequest is the optional JSON body accepted by the
// approve/decline endpoints. claimToken is the capability returned by the
// claim endpoint for the current lease.
type moderationDecisionRequest struct {
	ClaimToken string `json:"claimToken"`
	Note       string `json:"note"`
}

// claimItemRequest is the body of the claim endpoint.
type claimItemRequest struct {
	Type         string `json:"type"`
	ID           int    `json:"id"`
	LeaseSeconds int    `json:"leaseSeconds"`
}

func decodeJSONBody(c *web.Context, dst any) error {
	body := strings.TrimSpace(c.Request.Body)
	if body == "" {
		return nil
	}
	if err := json.NewDecoder(strings.NewReader(body)).Decode(dst); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	return nil
}

// moderationClaimErrorResponse maps a *entity.ModerationClaimError to the
// matching HTTP status and JSON body.
func moderationClaimErrorResponse(c *web.Context, err error) error {
	claimErr, ok := errors.Cause(err).(*entity.ModerationClaimError)
	if !ok {
		return c.Failure(err)
	}

	status := http.StatusConflict
	switch claimErr.Code {
	case entity.ModerationClaimErrNotFound, entity.ModerationClaimErrInvalidType:
		if claimErr.Code == entity.ModerationClaimErrNotFound {
			status = http.StatusNotFound
		} else {
			status = http.StatusBadRequest
		}
	case entity.ModerationClaimErrExpired:
		status = http.StatusGone
	case entity.ModerationClaimErrRequired:
		status = http.StatusBadRequest
	}

	return c.JSON(status, web.Map{
		"error":   claimErr.Code,
		"message": claimErr.Message,
		"claim":   claimErr.Claim,
	})
}

// ClaimModerationItem claims (or renews/takes over) the lease on a pending item.
func ClaimModerationItem() web.HandlerFunc {
	return func(c *web.Context) error {
		var req claimItemRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}
		if req.ID <= 0 {
			return c.BadRequest(web.Map{"error": "invalid item id"})
		}

		claim := &cmd.ClaimModerationItem{
			Type:   req.Type,
			ItemID: req.ID,
		}
		if req.LeaseSeconds > 0 {
			claim.Lease = time.Duration(req.LeaseSeconds) * time.Second
		}

		if err := bus.Dispatch(c, claim); err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		return c.Ok(web.Map{
			"outcome": claim.Outcome,
			"claim":   claim.Result,
		})
	}
}

// ReleaseModerationClaim releases the caller's lease on an item.
func ReleaseModerationClaim() web.HandlerFunc {
	return func(c *web.Context) error {
		itemType := c.Param("type")
		itemID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid item ID"})
		}

		var req moderationDecisionRequest
		_ = decodeJSONBody(c, &req)

		release := &cmd.ReleaseModerationClaim{
			Type:   itemType,
			ItemID: itemID,
			Token:  req.ClaimToken,
		}
		if err := bus.Dispatch(c, release); err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		return c.Ok(web.Map{"released": release.Result})
	}
}

// submitClaimDecision runs the lease-guarded conditional decision and returns
// the result. The handler enqueues notifications only when Performed is true.
func submitClaimDecision(c *web.Context, itemType string, itemID int, decision, token, note string) (*cmd.ModerationDecisionResult, error) {
	submit := &cmd.SubmitModerationDecision{
		Type:       itemType,
		ItemID:     itemID,
		Decision:   decision,
		ClaimToken: token,
		Note:       note,
	}
	if err := bus.Dispatch(c, submit); err != nil {
		return nil, err
	}
	return submit.Result, nil
}

// ApprovePost approves a post under the caller's current claim.
func ApprovePost() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		result, err := submitClaimDecision(c, entity.ModerationItemPost, postID,
			entity.ModerationDecisionApproved, req.ClaimToken, req.Note)
		if err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		if result.Duplicate {
			return c.Ok(web.Map{"duplicated": true, "decision": result.Decision})
		}

		getPost := &query.GetPostByID{PostID: postID}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		// Only the request that actually performed the transition enqueues the
		// held-back notifications; retries hit the Duplicate branch above.
		c.Enqueue(tasks.NotifyAboutApprovedPost(getPost.Result, c.User().ID))
		return c.Ok(web.Map{"duplicated": false, "decision": result.Decision})
	}
}

// DeclinePost declines (deletes) a post under the caller's current claim.
func DeclinePost() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		if _, err := submitClaimDecision(c, entity.ModerationItemPost, postID,
			entity.ModerationDecisionDeclined, req.ClaimToken, req.Note); err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		return c.Ok(web.Map{})
	}
}

// ApproveComment approves a comment under the caller's current claim.
func ApproveComment() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		result, err := submitClaimDecision(c, entity.ModerationItemComment, commentID,
			entity.ModerationDecisionApproved, req.ClaimToken, req.Note)
		if err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		if result.Duplicate {
			return c.Ok(web.Map{"duplicated": true, "decision": result.Decision})
		}

		getPost := &query.GetPostByID{PostID: result.PostID}
		getComment := &query.GetCommentByID{CommentID: commentID}
		if err := bus.Dispatch(c, getPost, getComment); err != nil {
			return c.Failure(err)
		}

		// A comment on a still-pending post stays staff-only.
		if getPost.Result.IsApproved {
			c.Enqueue(tasks.NotifyAboutApprovedComment(getComment.Result, getPost.Result, c.User().ID))
		}
		return c.Ok(web.Map{"duplicated": false, "decision": result.Decision})
	}
}

// DeclineComment declines (deletes) a comment under the caller's current claim.
func DeclineComment() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		if _, err := submitClaimDecision(c, entity.ModerationItemComment, commentID,
			entity.ModerationDecisionDeclined, req.ClaimToken, req.Note); err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		return c.Ok(web.Map{})
	}
}

// DeclinePostAndBlock declines (deletes) a post and blocks the author.
func DeclinePostAndBlock() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		getPost := &query.GetPostByID{PostID: postID}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		result, err := submitClaimDecision(c, entity.ModerationItemPost, postID,
			entity.ModerationDecisionDeclined, req.ClaimToken, req.Note)
		if err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		// Blocking is an idempotent profile update; run it on retries too so a
		// crash between the decision and the block is self-healing.
		if err := bus.Dispatch(c, &cmd.BlockUser{UserID: getPost.Result.User.ID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{"duplicated": result.Duplicate})
	}
}

// DeclineCommentAndBlock declines (deletes) a comment and blocks the author.
func DeclineCommentAndBlock() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		getComment := &query.GetCommentByID{CommentID: commentID}
		if err := bus.Dispatch(c, getComment); err != nil {
			return c.Failure(err)
		}

		result, err := submitClaimDecision(c, entity.ModerationItemComment, commentID,
			entity.ModerationDecisionDeclined, req.ClaimToken, req.Note)
		if err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		if err := bus.Dispatch(c, &cmd.BlockUser{UserID: getComment.Result.User.ID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{"duplicated": result.Duplicate})
	}
}

// ApprovePostAndVerify approves a post under the claim and trusts the author.
func ApprovePostAndVerify() web.HandlerFunc {
	return func(c *web.Context) error {
		postID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid post ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		getPost := &query.GetPostByID{PostID: postID}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		result, err := submitClaimDecision(c, entity.ModerationItemPost, postID,
			entity.ModerationDecisionApproved, req.ClaimToken, req.Note)
		if err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		if !result.Duplicate {
			c.Enqueue(tasks.NotifyAboutApprovedPost(getPost.Result, c.User().ID))
		}

		if err := bus.Dispatch(c, &cmd.TrustUser{UserID: getPost.Result.User.ID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{"duplicated": result.Duplicate})
	}
}

// ApproveCommentAndVerify approves a comment under the claim and trusts the author.
func ApproveCommentAndVerify() web.HandlerFunc {
	return func(c *web.Context) error {
		commentID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			return c.BadRequest(web.Map{"error": "Invalid comment ID"})
		}

		var req moderationDecisionRequest
		if err := decodeJSONBody(c, &req); err != nil {
			return c.BadRequest(web.Map{"error": "invalid JSON body"})
		}

		getComment := &query.GetCommentByID{CommentID: commentID}
		if err := bus.Dispatch(c, getComment); err != nil {
			return c.Failure(err)
		}

		result, err := submitClaimDecision(c, entity.ModerationItemComment, commentID,
			entity.ModerationDecisionApproved, req.ClaimToken, req.Note)
		if err != nil {
			return moderationClaimErrorResponse(c, err)
		}

		if !result.Duplicate {
			getPost := &query.GetPostByID{PostID: result.PostID}
			if err := bus.Dispatch(c, getPost); err != nil {
				return c.Failure(err)
			}
			if getPost.Result.IsApproved {
				c.Enqueue(tasks.NotifyAboutApprovedComment(getComment.Result, getPost.Result, c.User().ID))
			}
		}

		if err := bus.Dispatch(c, &cmd.TrustUser{UserID: getComment.Result.User.ID}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{"duplicated": result.Duplicate})
	}
}
