package webhook

import (
	"strings"
	"time"

	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/pkg/env"
)

// nextBackoff returns the delay before the next attempt, using exponential
// backoff based on how many attempts have already happened:
//
//	base * 2^(attempts-1), capped at MaxRetryInterval.
func nextBackoff(attempts int) time.Time {
	cfg := env.Config.Webhook
	delay := cfg.RetryInterval
	for i := 1; i < attempts && delay < cfg.MaxRetryInterval; i++ {
		if delay *= 2; delay > cfg.MaxRetryInterval {
			delay = cfg.MaxRetryInterval
		}
	}
	return time.Now().Add(delay)
}

// redactResponse is the service-side wrapper around the shared DTO helper so
// call sites read naturally.
func redactResponse(statusCode int, body []byte, transportError string) string {
	return dto.RedactedWebhookError(statusCode, body, transportError)
}

// sensitiveHeaderFragments mirrors dto.sensitiveHeaderFragments for service-side
// checks (e.g. tests and any future internal auditing).
var sensitiveHeaderFragments = []string{
	"authorization",
	"token",
	"secret",
	"password",
	"api-key",
	"apikey",
}

const redactedHeaderValue = "[REDACTED]"

// redactHeaders returns a copy of headers with sensitive values masked. The
// original map (the snapshot used for the actual HTTP request) is never mutated.
func redactHeaders(headers map[string]string) map[string]string {
	redacted := make(map[string]string, len(headers))
	for name, value := range headers {
		lower := strings.ToLower(name)
		masked := false
		for _, fragment := range sensitiveHeaderFragments {
			if strings.Contains(lower, fragment) {
				masked = true
				break
			}
		}
		if masked {
			redacted[name] = redactedHeaderValue
		} else {
			redacted[name] = value
		}
	}
	return redacted
}
