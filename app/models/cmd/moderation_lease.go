package cmd

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
)

// DefaultModerationLease is how long a claim stays valid when the caller does
// not specify a lease duration. The frontend renews the claim periodically.
const DefaultModerationLease = 2 * time.Minute

// ClaimModerationItem atomically claims (or renews / takes over) the lease on
// a pending post or comment.
//
// Outcome is one of "claimed" (new lease), "renewed" (same claimant extended
// the lease, token unchanged) or "taken_over" (previous lease had expired or
// been released and this caller now holds it).
//
// If another staff member holds a valid lease, the command returns a
// *entity.ModerationClaimError with Code claim_held and the current claim.
type ClaimModerationItem struct {
	Type   string // entity.ModerationItemPost | entity.ModerationItemComment
	ItemID int

	// Lease is the requested lease length. Zero uses DefaultModerationLease.
	Lease time.Duration

	Outcome string
	Result  *entity.ModerationClaim
}

// ReleaseModerationClaim releases the caller's current lease on an item.
// Releasing a lease you do not hold is a no-op success (the item may already
// have been taken over). Token, when provided, must match the current token.
type ReleaseModerationClaim struct {
	Type   string
	ItemID int
	Token  string
	Result bool
}

// ModerationDecisionResult describes the outcome of a conditional submit.
type ModerationDecisionResult struct {
	// Performed is true when THIS call transitioned the item to the decision
	// state. Only then may the caller enqueue the approval notifications.
	Performed bool
	// Duplicate is true when the call is a retry of a decision already made
	// under the same claim token. No state change and no notification happens.
	Duplicate bool
	// Decision is "approved" or "declined".
	Decision string
	// PostID is the post the comment belongs to (only set for comment decisions).
	PostID int
	Claim  *entity.ModerationClaim
}

// SubmitModerationDecision conditionally approves or declines a pending item
// under a valid claim. The transition and the audit row happen in one
// transaction, so concurrent/retry requests can never produce two state
// changes or two decision records.
type SubmitModerationDecision struct {
	Type       string
	ItemID     int
	Decision   string // entity.ModerationDecisionApproved | entity.ModerationDecisionDeclined
	ClaimToken string
	// Note is an optional moderator note recorded in the audit detail. It is
	// part of the audited decision and never overwrites another moderator's
	// note because each decision is a single conditional write.
	Note string

	Result *ModerationDecisionResult
}
