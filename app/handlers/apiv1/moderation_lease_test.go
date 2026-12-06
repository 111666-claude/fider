package apiv1_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

// TestClaimModerationItemHandler_ForwardsLease verifies the claim endpoint
// decodes the body and returns the claim payload.
func TestClaimModerationItemHandler_ForwardsLease(t *testing.T) {
	RegisterT(t)

	var received *cmd.ClaimModerationItem
	bus.AddHandler(func(ctx context.Context, c *cmd.ClaimModerationItem) error {
		received = c
		c.Outcome = "claimed"
		c.Result = &entity.ModerationClaim{ID: 11, ItemType: "post", ItemID: 7, Token: "claim-token", ExpiresAt: time.Now().Add(time.Minute)}
		return nil
	})

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow)
	code, body := server.ExecutePostAsJSON(apiv1.ClaimModerationItem(), `{"type":"post","id":7,"leaseSeconds":45}`)

	Expect(code).Equals(http.StatusOK)
	Expect(received).IsNotNil()
	Expect(received.Type).Equals("post")
	Expect(received.ItemID).Equals(7)
	Expect(received.Lease).Equals(45 * time.Second)
	Expect(body.String("outcome")).Equals("claimed")
	Expect(body.String("claim.token")).Equals("claim-token")
}

// TestApprovePostHandler_EnqueuesNotificationOnlyOnPerformed verifies the
// HTTP boundary of the idempotency guarantee: the first (performed) submit
// enqueues exactly one approval task; a retried duplicate enqueues none.
func TestApprovePostHandler_EnqueuesNotificationOnlyOnPerformed(t *testing.T) {
	RegisterT(t)

	var submitCalls int
	bus.AddHandler(func(ctx context.Context, d *cmd.SubmitModerationDecision) error {
		submitCalls++
		if submitCalls == 1 {
			d.Result = &cmd.ModerationDecisionResult{Performed: true, Duplicate: false, Decision: "approved"}
		} else {
			d.Result = &cmd.ModerationDecisionResult{Performed: false, Duplicate: true, Decision: "approved"}
		}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByID) error {
		q.Result = &entity.Post{ID: 42, Number: 9, Slug: "race-post", Title: "Race post", IsApproved: true}
		return nil
	})

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow).AddParam("id", 42)

	code, body := server.ExecutePostAsJSON(apiv1.ApprovePost(), `{"claimToken":"tok-1"}`)
	Expect(code).Equals(http.StatusOK)
	Expect(string(body.Raw("duplicated"))).Equals("false")
	Expect(server.Tasks()).HasLen(1)
	Expect(server.Tasks()[0].Name).Equals("Notify about approved post")

	// Simulate the client retrying the same request after a lost response.
	code, body = server.ExecutePostAsJSON(apiv1.ApprovePost(), `{"claimToken":"tok-1"}`)
	Expect(code).Equals(http.StatusOK)
	Expect(string(body.Raw("duplicated"))).Equals("true")
	Expect(server.Tasks()).HasLen(1) // still exactly one notification task
	Expect(submitCalls).Equals(2)
}

// TestApprovePostHandler_ClaimConflictsMapToStatus verifies lease errors map
// to the right HTTP status and that no notification is enqueued.
func TestApprovePostHandler_ClaimConflictsMapToStatus(t *testing.T) {
	testcases := []struct {
		name       string
		code       string
		wantStatus int
	}{
		{"held by other", entity.ModerationClaimErrHeldByOther, http.StatusConflict},
		{"expired lease", entity.ModerationClaimErrExpired, http.StatusGone},
		{"invalid token", entity.ModerationClaimErrInvalidToken, http.StatusConflict},
		{"missing token", entity.ModerationClaimErrRequired, http.StatusBadRequest},
		{"not found", entity.ModerationClaimErrNotFound, http.StatusNotFound},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			RegisterT(t)
			bus.AddHandler(func(ctx context.Context, d *cmd.SubmitModerationDecision) error {
				return &entity.ModerationClaimError{
					Code:    tc.code,
					Message: "boom",
					Claim:   &entity.ModerationClaim{ClaimantName: "Arya Stark"},
				}
			})

			server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow).AddParam("id", 42)
			code, body := server.ExecutePostAsJSON(apiv1.ApprovePost(), `{"claimToken":"bad"}`)

			Expect(code).Equals(tc.wantStatus)
			Expect(body.String("error")).Equals(tc.code)
			Expect(body.String("claim.claimantName")).Equals("Arya Stark")
			Expect(server.Tasks()).HasLen(0)
		})
	}
}

// TestApproveCommentHandler_PerformedEnqueuesCommentNotification verifies the
// comment path resolves the post id from the conditional submit result and
// enqueues the comment notification when the parent post is approved.
func TestApproveCommentHandler_PerformedEnqueuesCommentNotification(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, d *cmd.SubmitModerationDecision) error {
		d.Result = &cmd.ModerationDecisionResult{
			Performed: true, Duplicate: false, Decision: "approved", PostID: 77,
		}
		return nil
	})
	var gotPostID int
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByID) error {
		gotPostID = q.PostID
		q.Result = &entity.Post{ID: 77, Number: 3, Slug: "parent", Title: "Parent", IsApproved: true}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetCommentByID) error {
		q.Result = &entity.Comment{ID: 9, Content: "nice"}
		return nil
	})

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow).AddParam("id", 9)
	code, _ := server.ExecutePostAsJSON(apiv1.ApproveComment(), `{"claimToken":"ct"}`)
	Expect(code).Equals(http.StatusOK)
	Expect(gotPostID).Equals(77)
	Expect(server.Tasks()).HasLen(1)
	Expect(server.Tasks()[0].Name).Equals("Notify about approved comment")
}

// TestReleaseModerationClaimHandler verifies the release route params.
func TestReleaseModerationClaimHandler(t *testing.T) {
	RegisterT(t)

	var received *cmd.ReleaseModerationClaim
	bus.AddHandler(func(ctx context.Context, c *cmd.ReleaseModerationClaim) error {
		received = c
		c.Result = true
		return nil
	})

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow).
		AddParam("type", "post").AddParam("id", 5)
	code, body := server.ExecutePostAsJSON(apiv1.ReleaseModerationClaim(), `{"claimToken":"tok"}`)
	Expect(code).Equals(http.StatusOK)
	Expect(received.Type).Equals("post")
	Expect(received.ItemID).Equals(5)
	Expect(received.Token).Equals("tok")
	Expect(string(body.Raw("released"))).Equals("true")
}
