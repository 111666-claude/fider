package webhook

import (
	"strings"
	"testing"
	"time"

	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/pkg/env"
)

func TestRedactHeaders_MasksSensitiveValues(t *testing.T) {
	headers := map[string]string{
		"Authorization":    "Bearer super-secret",
		"X-Api-Key":        "abc123",
		"X-Token":          "tok",
		"X-Service-Secret": "s",
		"Content-Type":     "application/json",
		"X-Trace":          "trace-1",
	}

	redacted := redactHeaders(headers)

	if redacted["Authorization"] != redactedHeaderValue {
		t.Fatalf("Authorization not redacted: %q", redacted["Authorization"])
	}
	if redacted["X-Api-Key"] != redactedHeaderValue {
		t.Fatalf("X-Api-Key not redacted: %q", redacted["X-Api-Key"])
	}
	if redacted["X-Token"] != redactedHeaderValue {
		t.Fatalf("X-Token not redacted: %q", redacted["X-Token"])
	}
	if redacted["X-Service-Secret"] != redactedHeaderValue {
		t.Fatalf("X-Service-Secret not redacted: %q", redacted["X-Service-Secret"])
	}
	if redacted["Content-Type"] != "application/json" {
		t.Fatalf("non-sensitive header changed: %q", redacted["Content-Type"])
	}
	if redacted["X-Trace"] != "trace-1" {
		t.Fatalf("non-sensitive header changed: %q", redacted["X-Trace"])
	}

	// The original map must be untouched so the real request keeps the secret.
	if headers["Authorization"] != "Bearer super-secret" {
		t.Fatalf("redactHeaders mutated the original map")
	}
}

func TestRedactResponse_TruncatesAndNormalizes(t *testing.T) {
	originalLimit := env.Config.Webhook.ResponseBodyLimit
	env.Config.Webhook.ResponseBodyLimit = 10
	t.Cleanup(func() { env.Config.Webhook.ResponseBodyLimit = originalLimit })

	got := dto.RedactedWebhookError(500, []byte("line1\nline2 with a long body"), "")
	if strings.Contains(got, "\n") {
		t.Fatalf("response not normalized to a single line: %q", got)
	}
	if !strings.HasPrefix(got, "HTTP 500") {
		t.Fatalf("missing status prefix: %q", got)
	}
	if !strings.Contains(got, "[truncated]") {
		t.Fatalf("long body not marked truncated: %q", got)
	}

	transport := dto.RedactedWebhookError(0, nil, "context deadline exceeded")
	if !strings.HasPrefix(transport, "request failed: context") {
		t.Fatalf("transport error not described: %q", transport)
	}
}

func TestNextBackoff_GrowsExponentiallyAndCaps(t *testing.T) {
	originalInterval := env.Config.Webhook.RetryInterval
	originalMax := env.Config.Webhook.MaxRetryInterval
	t.Cleanup(func() {
		env.Config.Webhook.RetryInterval = originalInterval
		env.Config.Webhook.MaxRetryInterval = originalMax
	})
	env.Config.Webhook.RetryInterval = time.Minute
	env.Config.Webhook.MaxRetryInterval = 10 * time.Minute

	start := time.Now()
	first := nextBackoff(1)
	second := nextBackoff(2)
	third := nextBackoff(3)

	d1 := first.Sub(start)
	d2 := second.Sub(start)
	d3 := third.Sub(start)
	if d1.Round(time.Second) != time.Minute {
		t.Fatalf("first backoff = %v, want ~1m", d1)
	}
	if d2.Round(time.Second) != 2*time.Minute {
		t.Fatalf("second backoff = %v, want ~2m", d2)
	}
	if d3.Round(time.Second) != 4*time.Minute {
		t.Fatalf("third backoff = %v, want ~4m", d3)
	}

	// Capped at MaxRetryInterval.
	capped := nextBackoff(100).Sub(start)
	if capped > 10*time.Minute+time.Second {
		t.Fatalf("backoff not capped: %v", capped)
	}
}

func TestNewEventID_IsUniqueAndPrefixed(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		id := newEventID()
		if !strings.HasPrefix(id, "evt_") {
			t.Fatalf("event ID missing prefix: %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate event ID generated: %q", id)
		}
		seen[id] = true
	}
}
