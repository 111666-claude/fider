package cmd

import (
	"time"

	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/webhook"
)

type TestWebhook struct {
	ID int

	Result *dto.WebhookTriggerResult
}

type TriggerWebhooks struct {
	Type  enum.WebhookType
	Props webhook.Props
}

type PreviewWebhook struct {
	Type    enum.WebhookType
	Url     string
	Content string

	Result *dto.WebhookPreviewResult
}

type GetWebhookProps struct {
	Type enum.WebhookType

	Result webhook.Props
}

// InsertWebhookDelivery persists a new delivery record for a business event
// that was (or is about to be) sent to a subscription.
type InsertWebhookDelivery struct {
	Delivery *entity.WebhookDelivery

	Result int
}

// UpdateWebhookDeliveryAfterAttempt persists the outcome of one delivery attempt.
type UpdateWebhookDeliveryAfterAttempt struct {
	EventID        string
	Status         enum.WebhookDeliveryStatus
	Attempts       int
	LastStatusCode int
	LastError      string
	NextAttemptAt  *time.Time
}

// ReplayWebhookDelivery re-attempts a single stored delivery using its request
// snapshot. It never creates a new business event.
type ReplayWebhookDelivery struct {
	WebhookID  int
	DeliveryID int

	Result *entity.WebhookDelivery
}

// RetryDueWebhookDeliveries is run by the scheduler to atomically claim due
// pending deliveries. Claimed rows have their next_attempt_at pushed forward so
// another scheduler tick (or another instance) cannot claim the same row while
// a worker task is in flight.
type RetryDueWebhookDeliveries struct {
	// Limit caps how many deliveries a single scheduler tick claims.
	Limit int

	Result []*entity.WebhookDelivery
}

// ProcessWebhookDelivery performs one attempt of a claimed delivery and
// persists its outcome. Used both by scheduler retries and by manual replays.
type ProcessWebhookDelivery struct {
	Delivery *entity.WebhookDelivery
	// Replay is true when an administrator explicitly asked for a redelivery:
	// failed/cancelled records are moved back to pending and get a fresh attempt
	// budget equal to the configured maximum.
	Replay bool
}

// CancelPendingWebhookDeliveries marks every still-pending delivery of a
// subscription as cancelled so that no further attempt can be made.
type CancelPendingWebhookDeliveries struct {
	WebhookID int
}
