package handlers_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/getfider/fider/app/handlers"
	"github.com/getfider/fider/app/middlewares"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

// The test webhook route is a POST (it fires an outbound request), so it must work
// when called the way the frontend's http.post does it: POST, JSON Content-Type,
// no body, through the CSRF middleware.
func TestTestWebhookHandler_POST(t *testing.T) {
	RegisterT(t)

	var triggeredID int
	bus.AddHandler(func(ctx context.Context, c *cmd.TestWebhook) error {
		triggeredID = c.ID
		c.Result = &dto.WebhookTriggerResult{Success: true, StatusCode: http.StatusOK}
		return nil
	})

	server := mock.NewServer()
	server.Use(middlewares.CSRF())

	code, query := server.
		WithURL("http://demo.test.fider.io/_api/admin/webhook/test/42").
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", 42).
		ExecutePostAsJSON(handlers.TestWebhook(), "")

	Expect(code).Equals(http.StatusOK)
	Expect(triggeredID).Equals(42)
	Expect(string(query.Raw("success"))).Equals("true")
	Expect(query.Int32("status_code")).Equals(http.StatusOK)
}

// The delivery history endpoint returns the API-safe (redacted) view of the
// subscription's deliveries.
func TestListWebhookDeliveriesHandler(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.ListWebhookDeliveries) error {
		Expect(q.WebhookID).Equals(7)
		q.Result = []*entity.WebhookDelivery{
			{
				ID:             99,
				EventID:        "evt_abc",
				WebhookID:      7,
				Type:           enum.WebhookNewPost,
				RequestURL:     "https://receiver.test/hook",
				HttpMethod:     http.MethodPost,
				HttpHeaders:    entity.HttpHeaders{"Authorization": "Bearer secret"},
				Status:         enum.DeliveryPending,
				Attempts:       2,
				MaxAttempts:    5,
				LastStatusCode: http.StatusInternalServerError,
				LastError:      "HTTP 500",
			},
		}
		return nil
	})

	server := mock.NewServer()
	server.Use(middlewares.CSRF())

	code, result := server.
		WithURL("http://demo.test.fider.io/_api/admin/webhook/deliveries/7").
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", 7).
		ExecuteAsJSON(handlers.ListWebhookDeliveries())

	Expect(code).Equals(http.StatusOK)
	Expect(result.Int32("deliveries[0].id")).Equals(99)
	Expect(result.String("deliveries[0].event_id")).Equals("evt_abc")
	// The raw Authorization header must never leave the server.
	Expect(result.String("deliveries[0].request_headers.Authorization")).Equals("[REDACTED]")
	Expect(result.Int32("deliveries[0].attempts")).Equals(2)
}

// The replay endpoint dispatches a ReplayWebhookDelivery with both the
// subscription and delivery ids and returns the redacted delivery.
func TestReplayWebhookDeliveryHandler(t *testing.T) {
	RegisterT(t)

	var replayCmd *cmd.ReplayWebhookDelivery
	bus.AddHandler(func(ctx context.Context, c *cmd.ReplayWebhookDelivery) error {
		replayCmd = c
		c.Result = &entity.WebhookDelivery{
			ID:             5,
			EventID:        "evt_xyz",
			WebhookID:      7,
			Type:           enum.WebhookNewPost,
			RequestURL:     "https://receiver.test/hook",
			HttpMethod:     http.MethodPost,
			HttpHeaders:    entity.HttpHeaders{"X-Token": "tok"},
			Status:         enum.DeliverySuccess,
			Attempts:       3,
			MaxAttempts:    5,
			LastStatusCode: http.StatusOK,
		}
		return nil
	})

	server := mock.NewServer()
	server.Use(middlewares.CSRF())

	code, result := server.
		WithURL("http://demo.test.fider.io/_api/admin/webhook/replay/7/5").
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", 7).
		AddParam("deliveryId", 5).
		ExecutePostAsJSON(handlers.ReplayWebhookDelivery(), "")

	Expect(code).Equals(http.StatusOK)
	Expect(replayCmd).IsNotNil()
	Expect(replayCmd.WebhookID).Equals(7)
	Expect(replayCmd.DeliveryID).Equals(5)
	Expect(result.String("event_id")).Equals("evt_xyz")
	Expect(result.String("request_headers.X-Token")).Equals("[REDACTED]")
}
