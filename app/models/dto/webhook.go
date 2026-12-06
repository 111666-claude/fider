package dto

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/env"
	"github.com/getfider/fider/app/pkg/webhook"
)

type WebhookTriggerResult struct {
	Webhook    *entity.Webhook `json:"webhook"`
	Props      webhook.Props   `json:"props"`
	Success    bool            `json:"success"`
	Url        string          `json:"url"`
	Content    string          `json:"content"`
	StatusCode int             `json:"status_code"`
	Message    string          `json:"message"`
	Error      string          `json:"error"`
}

type WebhookPreviewResult struct {
	Url     PreviewedField `json:"url"`
	Content PreviewedField `json:"content"`
}

type PreviewedField struct {
	Value   string `json:"value,omitempty"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// WebhookDelivery is the API-safe view of a delivery record. Sensitive
// headers are redacted and no secret material is ever serialized.
type WebhookDelivery struct {
	ID             int                        `json:"id"`
	EventID        string                     `json:"event_id"`
	WebhookID      int                        `json:"webhook_id"`
	Type           enum.WebhookType           `json:"type"`
	RequestURL     string                     `json:"request_url"`
	RequestContent string                     `json:"request_content"`
	HttpMethod     string                     `json:"http_method"`
	RequestHeaders map[string]string          `json:"request_headers"`
	Status         enum.WebhookDeliveryStatus `json:"status"`
	Attempts       int                        `json:"attempts"`
	MaxAttempts    int                        `json:"max_attempts"`
	LastStatusCode int                        `json:"last_status_code"`
	LastError      string                     `json:"last_error"`
	NextAttemptAt  *time.Time                 `json:"next_attempt_at"`
	CreatedAt      time.Time                  `json:"created_at"`
	UpdatedAt      time.Time                  `json:"updated_at"`
}

// sensitiveHeaderFragments lists header-name fragments whose values must never
// be serialized to an API response. Matching is case-insensitive.
var sensitiveHeaderFragments = []string{
	"authorization",
	"token",
	"secret",
	"password",
	"api-key",
	"apikey",
}

const redactedHeaderValue = "[REDACTED]"

// NewWebhookDelivery builds the API-safe view of a persisted delivery.
func NewWebhookDelivery(d *entity.WebhookDelivery) *WebhookDelivery {
	if d == nil {
		return nil
	}
	return &WebhookDelivery{
		ID:             d.ID,
		EventID:        d.EventID,
		WebhookID:      d.WebhookID,
		Type:           d.Type,
		RequestURL:     d.RequestURL,
		RequestContent: d.RequestContent,
		HttpMethod:     d.HttpMethod,
		RequestHeaders: redactHeaders(d.HttpHeaders),
		Status:         d.Status,
		Attempts:       d.Attempts,
		MaxAttempts:    d.MaxAttempts,
		LastStatusCode: d.LastStatusCode,
		LastError:      d.LastError,
		NextAttemptAt:  d.NextAttemptTime(),
		CreatedAt:      d.CreatedAt,
		UpdatedAt:      d.UpdatedAt,
	}
}

// NewWebhookDeliveries maps a slice of deliveries into API-safe views.
func NewWebhookDeliveries(deliveries []*entity.WebhookDelivery) []*WebhookDelivery {
	result := make([]*WebhookDelivery, 0, len(deliveries))
	for _, d := range deliveries {
		result = append(result, NewWebhookDelivery(d))
	}
	return result
}

func redactHeaders(headers map[string]string) map[string]string {
	redacted := make(map[string]string, len(headers))
	for name, value := range headers {
		if isSensitiveHeader(name) {
			redacted[name] = redactedHeaderValue
			continue
		}
		redacted[name] = value
	}
	return redacted
}

func isSensitiveHeader(name string) bool {
	lower := strings.ToLower(name)
	for _, fragment := range sensitiveHeaderFragments {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

// RedactedWebhookError builds a bounded, diagnostic-only description of a
// failed attempt. Response bodies are truncated and normalized to one line.
func RedactedWebhookError(statusCode int, body []byte, transportError string) string {
	limit := env.Config.Webhook.ResponseBodyLimit
	if limit <= 0 {
		limit = 2048
	}

	var b strings.Builder
	if transportError != "" {
		b.WriteString("request failed: ")
		b.WriteString(singleLine(transportError, limit))
		return b.String()
	}

	b.WriteString("HTTP ")
	if statusCode <= 0 {
		b.WriteString("000")
	} else {
		b.WriteString(strconv.Itoa(statusCode))
		if text := http.StatusText(statusCode); text != "" {
			b.WriteString(" ")
			b.WriteString(text)
		}
	}
	if len(body) > 0 {
		b.WriteString(": ")
		text := singleLine(string(body), limit)
		b.WriteString(text)
		if len(body) > limit {
			b.WriteString("…[truncated]")
		}
	}
	return b.String()
}

func singleLine(text string, limit int) string {
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.TrimSpace(text)
	if len(text) > limit {
		text = text[:limit]
	}
	return text
}
