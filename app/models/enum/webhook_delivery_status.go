package enum

// WebhookDeliveryStatus is the status of a single webhook delivery record
type WebhookDeliveryStatus int

const (
	// DeliveryPending means the delivery has not been accepted yet and is
	// awaiting its next (re)attempt
	DeliveryPending WebhookDeliveryStatus = 1
	// DeliverySuccess means the receiver accepted the request
	DeliverySuccess WebhookDeliveryStatus = 2
	// DeliveryFailed means all attempts were used and the receiver never accepted it
	DeliveryFailed WebhookDeliveryStatus = 3
	// DeliveryCancelled means the subscription was disabled or deleted while the
	// delivery was still pending; it must never be delivered afterwards
	DeliveryCancelled WebhookDeliveryStatus = 4
)

var webhookDeliveryStatusIDs = map[WebhookDeliveryStatus]string{
	DeliveryPending:   "pending",
	DeliverySuccess:   "success",
	DeliveryFailed:    "failed",
	DeliveryCancelled: "cancelled",
}

var webhookDeliveryStatusName = map[string]WebhookDeliveryStatus{
	"pending":   DeliveryPending,
	"success":   DeliverySuccess,
	"failed":    DeliveryFailed,
	"cancelled": DeliveryCancelled,
}

// MarshalText returns the Text version of the delivery status
func (status WebhookDeliveryStatus) MarshalText() ([]byte, error) {
	return []byte(webhookDeliveryStatusIDs[status]), nil
}

// UnmarshalText parses a string into a delivery status
func (status *WebhookDeliveryStatus) UnmarshalText(text []byte) error {
	*status = webhookDeliveryStatusName[string(text)]
	return nil
}

// Name returns the name of a delivery status
func (status WebhookDeliveryStatus) Name() string {
	name, ok := webhookDeliveryStatusIDs[status]
	if ok {
		return name
	}
	return "unknown"
}
