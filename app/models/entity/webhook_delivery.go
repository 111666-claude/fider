package entity

import (
	"database/sql"
	"time"

	"github.com/getfider/fider/app/models/enum"
)

// WebhookDelivery is the durable record of one business event being delivered
// to one webhook subscription. The rendered request is stored as a snapshot so
// that a replay resends the same request without creating a new business event.
type WebhookDelivery struct {
	ID             int              `json:"id" db:"id"`
	EventID        string           `json:"event_id" db:"event_id"`
	WebhookID      int              `json:"webhook_id" db:"webhook_id"`
	TenantID       int              `json:"tenant_id" db:"tenant_id"`
	Type           enum.WebhookType `json:"type" db:"type"`
	RequestURL     string           `json:"request_url" db:"request_url"`
	RequestContent string           `json:"request_content" db:"request_content"`
	HttpMethod     string           `json:"http_method" db:"http_method"`
	// HttpHeaders holds the original headers used for the actual HTTP request.
	// They are never serialized to API responses (json:"-"): the handler layer
	// exposes a redacted copy.
	HttpHeaders    HttpHeaders                `json:"-" db:"http_headers"`
	Status         enum.WebhookDeliveryStatus `json:"status" db:"status"`
	Attempts       int                        `json:"attempts" db:"attempts"`
	MaxAttempts    int                        `json:"max_attempts" db:"max_attempts"`
	LastStatusCode int                        `json:"last_status_code" db:"last_status_code"`
	LastError      string                     `json:"last_error" db:"last_error"`
	// NextAttemptAt is NULL once the delivery reached a terminal state. It is
	// not JSON-serialized directly: the API DTO exposes NextAttemptTime().
	NextAttemptAt sql.NullTime `json:"-" db:"next_attempt_at"`
	CreatedAt     time.Time    `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at" db:"updated_at"`
}

// NextAttemptTime returns a pointer to the next attempt time, or nil when there
// is none (terminal state).
func (d *WebhookDelivery) NextAttemptTime() *time.Time {
	if !d.NextAttemptAt.Valid {
		return nil
	}
	t := d.NextAttemptAt.Time
	return &t
}

// SetNextAttempt schedules the next attempt at t.
func (d *WebhookDelivery) SetNextAttempt(t time.Time) {
	d.NextAttemptAt = sql.NullTime{Time: t, Valid: true}
}

// ClearNextAttempt marks the delivery as having no scheduled next attempt
// (terminal state).
func (d *WebhookDelivery) ClearNextAttempt() {
	d.NextAttemptAt = sql.NullTime{}
}
