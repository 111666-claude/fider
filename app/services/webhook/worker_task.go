package webhook

import (
	"context"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/worker"
)

// deliverWebhookTask builds the worker task that performs one attempt of a
// claimed delivery. It lives in this package to avoid an import cycle between
// the scheduler and the tasks package.
//
// The delivery record already holds a snapshot of the rendered request, so the
// task only resends that exact request: it never re-runs the business event
// that created the delivery and cannot create a new one. The tenant and all
// other values are carried on a freshly derived context rather than by mutating
// the shared worker.Context, so concurrent reads (e.g. by database/sql) cannot
// race with a value write.
func deliverWebhookTask(delivery *entity.WebhookDelivery) worker.Task {
	return worker.Task{
		Name: "Deliver webhook event " + delivery.EventID,
		Job: func(c *worker.Context) error {
			tenant := &query.GetTenantByID{TenantID: delivery.TenantID}
			if err := bus.Dispatch(c, tenant); err != nil {
				return c.Failure(err)
			}

			// Derive a private, immutable context for this attempt. The worker
			// context keeps its existing values (transaction, logging); the
			// tenant is added only on this derived copy.
			ctx := context.WithValue(c, app.TenantCtxKey, tenant.Result)

			if err := bus.Dispatch(ctx, &cmd.ProcessWebhookDelivery{Delivery: delivery}); err != nil {
				return c.Failure(err)
			}
			return nil
		},
	}
}
