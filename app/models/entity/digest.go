package entity

import "time"

// Digest delivery ledger statuses.
const (
	// DigestDeliveryPending is a newly created window that has not been sent.
	DigestDeliveryPending = "pending"
	// DigestDeliverySending is reserved for an in-progress attempt (not currently
	// used; transitions go pending/failed -> sent/failed atomically per run).
	DigestDeliverySending = "sending"
	// DigestDeliverySent means the digest email was accepted by the mailer.
	DigestDeliverySent = "sent"
	// DigestDeliveryFailed means the last send attempt failed and the window
	// is eligible for retry on the next job run.
	DigestDeliveryFailed = "failed"
	// DigestDeliverySkipped means the window had no events visible to the user
	// after permission re-check (e.g. all posts became invisible).
	DigestDeliverySkipped = "skipped"
)

// DigestEvent is one collected post event queued for a user's daily digest.
// Rows are append-only buffer records; the send-time visibility columns come
// from the joined posts/users state and are used for the permission re-check.
type DigestEvent struct {
	ID         int       `db:"id"`
	TenantID   int       `db:"tenant_id"`
	UserID     int       `db:"user_id"`
	PostID     int       `db:"post_id"`
	EventKind  string    `db:"event_kind"`
	EventKey   string    `db:"event_key"`
	ActorName  string    `db:"actor_name"`
	Title      string    `db:"title"`
	Excerpt    string    `db:"excerpt"`
	EventAt    time.Time `db:"event_at"`
	WindowDate time.Time `db:"window_date"`

	// Current post state (joined at send time, never trusted from the buffer).
	PostNumber   int    `db:"post_number"`
	PostSlug     string `db:"post_slug"`
	PostStatus   int    `db:"post_status"`
	PostApproved bool   `db:"is_approved"`
	PostOwnerID  int    `db:"post_user_id"`
}

// DigestWindow is one (user, local calendar day) digest group returned by the
// due-windows query together with the recipient and tenant presentation data.
type DigestWindow struct {
	TenantID       int       `db:"tenant_id"`
	TenantName     string    `db:"tenant_name"`
	Subdomain      string    `db:"subdomain"`
	CNAME          string    `db:"cname"`
	Locale         string    `db:"locale"`
	UserID         int       `db:"user_id"`
	UserName       string    `db:"user_name"`
	Email          string    `db:"email"`
	Role           int       `db:"role"`
	Timezone       string    `db:"timezone"`
	WindowDate     time.Time `db:"window_date"`
	EventCount     int       `db:"event_count"`
	DeliveryStatus string    `db:"delivery_status"`
	Attempts       int       `db:"attempts"`
}

// DigestDelivery is the per-window send ledger row.
type DigestDelivery struct {
	ID         int        `db:"id"`
	TenantID   int        `db:"tenant_id"`
	UserID     int        `db:"user_id"`
	WindowDate time.Time  `db:"window_date"`
	Status     string     `db:"status"`
	Attempts   int        `db:"attempts"`
	EventCount int        `db:"event_count"`
	LastError  string     `db:"last_error"`
	SentAt     *time.Time `db:"sent_at"`
	UpdatedAt  time.Time  `db:"updated_at"`
}
