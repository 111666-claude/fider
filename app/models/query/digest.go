package query

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
)

// GetDigestWindowGroups returns every (digest-enabled user, local window date)
// group that has collected events, together with the current delivery ledger
// status and the recipient/tenant presentation data. Window closure in the
// user's timezone is decided by the orchestrator.
type GetDigestWindowGroups struct {
	Result []*entity.DigestWindow
}

// GetDigestEventsForWindow returns the collected events of one user/window
// that the user is still authorized to see at send time. Posts that were
// deleted or became non-approved, accounts that were deactivated or suppressed,
// users who turned the digest off, and posts the user explicitly unsubscribed
// from are filtered out so revoked content can never leak.
type GetDigestEventsForWindow struct {
	TenantID   int
	UserID     int
	WindowDate time.Time

	Result []*entity.DigestEvent
}
