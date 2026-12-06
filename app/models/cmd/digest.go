package cmd

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
)

// QueueDigestEvent records one post event for a user's daily digest buffer.
// The write is idempotent on (tenant_id, user_id, event_key), so retried
// event deliveries never produce duplicate digest entries.
type QueueDigestEvent struct {
	TenantID  int
	UserID    int
	PostID    int
	EventKind string
	EventKey  string
	ActorName string
	Title     string
	Excerpt   string
	// EventAt is the event occurrence time; zero means "now".
	EventAt time.Time
	// Timezone is the recipient's IANA timezone used to assign window_date.
	Timezone string
}

// EnsureDigestDelivery creates the ledger row for a user/window if it does
// not exist and returns the current row.
type EnsureDigestDelivery struct {
	TenantID   int
	UserID     int
	WindowDate time.Time

	Result *entity.DigestDelivery
}

// MarkDigestDeliverySent finalizes a window after the digest email was handed
// to the mailer successfully.
type MarkDigestDeliverySent struct {
	TenantID   int
	UserID     int
	WindowDate time.Time
	EventCount int
	SentAt     time.Time
}

// MarkDigestDeliverySkipped finalizes a window that has no visible events.
type MarkDigestDeliverySkipped struct {
	TenantID   int
	UserID     int
	WindowDate time.Time
}

// MarkDigestDeliveryFailed records a send failure so the window is retried.
type MarkDigestDeliveryFailed struct {
	TenantID   int
	UserID     int
	WindowDate time.Time
	Error      string
}
