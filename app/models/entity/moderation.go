package entity

import (
	"fmt"
	"time"
)

// Moderation item kinds.
const (
	ModerationItemPost    = "post"
	ModerationItemComment = "comment"
)

// Moderation claim statuses.
const (
	ModerationClaimActive    = "active"
	ModerationClaimReleased  = "released"
	ModerationClaimCompleted = "completed"
)

// Moderation decisions recorded on a claim.
const (
	ModerationDecisionApproved = "approved"
	ModerationDecisionDeclined = "declined"
)

// Audit actions written to moderation_audit_events.
const (
	ModerationAuditClaim         = "claim"          // first claim (or claim after release)
	ModerationAuditClaimTakeover = "claim_takeover" // lease expired and another moderator took over
	ModerationAuditClaimDenied   = "claim_denied"   // claim rejected because a valid lease is held
	ModerationAuditRelease       = "release"        // claimant released the lease
	ModerationAuditApprove       = "approve"
	ModerationAuditDecline       = "decline"
	ModerationAuditSubmitDenied  = "submit_denied" // conditional submit rejected (bad/expired token)
)

// ModerationClaim is the current lease held on a pending moderation item.
// There is at most one row per (tenant, item type, item id).
type ModerationClaim struct {
	ID             int64  `json:"claimId"`
	TenantID       int    `json:"-"`
	ItemType       string `json:"type"`
	ItemID         int    `json:"id"`
	ClaimantUserID int    `json:"claimantUserId"`
	ClaimantName   string `json:"claimantName,omitempty"`
	// Token is the opaque capability a client must present to submit a
	// decision under this claim. It is only serialized to the claimant.
	Token       string     `json:"token,omitempty"`
	Status      string     `json:"status"`
	Decision    string     `json:"decision,omitempty"`
	ClaimedAt   time.Time  `json:"claimedAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	ReleasedAt  *time.Time `json:"releasedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

// IsActiveFor reports whether the claim is still a valid lease at now.
func (c *ModerationClaim) IsActiveFor(now time.Time) bool {
	return c != nil && c.Status == ModerationClaimActive && c.ExpiresAt.After(now)
}

// ModerationAuditEvent is an append-only record of a moderation coordination
// event or decision.
type ModerationAuditEvent struct {
	ID          int64          `json:"eventId"`
	TenantID    int            `json:"-"`
	ItemType    string         `json:"type"`
	ItemID      int            `json:"id"`
	ActorUserID *int           `json:"actorUserId,omitempty"`
	ActorName   string         `json:"actorName,omitempty"`
	Action      string         `json:"action"`
	Result      string         `json:"result,omitempty"`
	Detail      map[string]any `json:"detail,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// ModerationClaimError is returned when a claim or conditional submission
// cannot proceed because of lease/ownership/state rules. Handlers map Code to
// an HTTP status (404 for not_found, 409 for conflicts, 410 for expiry).
type ModerationClaimError struct {
	Code    string           `json:"code"`
	Message string           `json:"message"`
	Claim   *ModerationClaim `json:"claim,omitempty"`
}

func (e *ModerationClaimError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("moderation claim error: %s", e.Code)
}

// Moderation claim error codes.
const (
	ModerationClaimErrInvalidType      = "invalid_item_type"
	ModerationClaimErrNotFound         = "item_not_found"
	ModerationClaimErrNotPending       = "item_not_pending"
	ModerationClaimErrHeldByOther      = "claim_held"
	ModerationClaimErrExpired          = "claim_expired"
	ModerationClaimErrInvalidToken     = "invalid_claim_token"
	ModerationClaimErrRequired         = "claim_token_required"
	ModerationClaimErrAlreadyDecided   = "already_decided"
	ModerationClaimErrDecisionMismatch = "decision_mismatch"
)
