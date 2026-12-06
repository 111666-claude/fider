package postgres

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/env"
)

const webhookDeliveryColumns = `
	id, event_id, webhook_id, tenant_id, type, request_url, request_content,
	http_method, http_headers, status, attempts, max_attempts, last_status_code,
	last_error, next_attempt_at, created_at, updated_at`

func insertWebhookDelivery(ctx context.Context, c *cmd.InsertWebhookDelivery) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		d := c.Delivery
		err := trx.Get(&c.Result, `
			INSERT INTO webhook_deliveries
				(event_id, webhook_id, tenant_id, type, request_url, request_content,
				 http_method, http_headers, status, attempts, max_attempts,
				 last_status_code, last_error, next_attempt_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			RETURNING id`,
			d.EventID, d.WebhookID, d.TenantID, d.Type, d.RequestURL, d.RequestContent,
			d.HttpMethod, d.HttpHeaders, d.Status, d.Attempts, d.MaxAttempts,
			d.LastStatusCode, d.LastError, d.NextAttemptAt)
		if err != nil {
			return err
		}
		d.ID = c.Result

		// Bounded history: keep only the newest N records of this subscription.
		limit := env.Config.Webhook.DeliveryHistoryLimit
		if limit > 0 {
			if _, err = trx.Execute(`
				DELETE FROM webhook_deliveries
				WHERE webhook_id = $1 AND tenant_id = $2
				  AND id NOT IN (
					SELECT id FROM webhook_deliveries
					WHERE webhook_id = $1 AND tenant_id = $2
					ORDER BY id DESC LIMIT $3
				  )`, d.WebhookID, d.TenantID, limit); err != nil {
				return err
			}
		}
		return nil
	})
}

func updateWebhookDeliveryAfterAttempt(ctx context.Context, c *cmd.UpdateWebhookDeliveryAfterAttempt) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		_, err := trx.Execute(`
			UPDATE webhook_deliveries
			SET status = $3,
			    attempts = $4,
			    last_status_code = $5,
			    last_error = $6,
			    next_attempt_at = $7,
			    updated_at = NOW()
			WHERE tenant_id = $1 AND event_id = $2`,
			tenant.ID, c.EventID, c.Status, c.Attempts, c.LastStatusCode, c.LastError, c.NextAttemptAt)
		return err
	})
}

// retryDueWebhookDeliveries atomically claims due pending deliveries across all
// tenants. Claiming pushes next_attempt_at into the future (a visibility
// timeout), so concurrent schedulers or a restart mid-flight cannot pick the
// same delivery twice before it has been processed. The worker task resets
// next_attempt_at according to the real outcome of the attempt.
//
// Runs from the cron scheduler, which has no tenant in its context: the join
// against webhooks both scopes deliveries to subscriptions that still exist and
// enforces the "disabled subscriptions are not delivered" rule.
func retryDueWebhookDeliveries(ctx context.Context, c *cmd.RetryDueWebhookDeliveries) error {
	return using(ctx, func(trx *dbx.Trx, _ *entity.Tenant, _ *entity.User) error {
		limit := c.Limit
		if limit <= 0 {
			limit = env.Config.Webhook.SchedulerBatchSize
		}

		claimUntil := time.Now().Add(env.Config.Webhook.RetryInterval)
		deliveries := []*entity.WebhookDelivery{}
		err := trx.Select(&deliveries, `
			UPDATE webhook_deliveries AS wd
			SET next_attempt_at = $1, updated_at = NOW()
			WHERE wd.id IN (
				SELECT d.id
				FROM webhook_deliveries d
				INNER JOIN webhooks w ON w.id = d.webhook_id AND w.tenant_id = d.tenant_id
				WHERE d.status = $2
				  AND d.next_attempt_at IS NOT NULL
				  AND d.next_attempt_at <= NOW()
				  AND w.status = $3
				ORDER BY d.next_attempt_at ASC
				LIMIT $4
			)
			RETURNING `+webhookDeliveryColumns,
			claimUntil, enum.DeliveryPending, enum.WebhookEnabled, limit)
		if err != nil {
			return err
		}
		c.Result = deliveries
		return nil
	})
}

func getWebhookDeliveryByID(ctx context.Context, q *query.GetWebhookDeliveryByID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		delivery := &entity.WebhookDelivery{}
		err := trx.Get(delivery, `
			SELECT `+webhookDeliveryColumns+`
			FROM webhook_deliveries
			WHERE tenant_id = $1 AND webhook_id = $2 AND id = $3`,
			tenant.ID, q.WebhookID, q.ID)
		if err != nil {
			return err
		}
		q.Result = delivery
		return nil
	})
}

func getWebhookDeliveryByEventID(ctx context.Context, q *query.GetWebhookDeliveryByEventID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		delivery := &entity.WebhookDelivery{}
		err := trx.Get(delivery, `
			SELECT `+webhookDeliveryColumns+`
			FROM webhook_deliveries
			WHERE tenant_id = $1 AND event_id = $2`,
			tenant.ID, q.EventID)
		if err != nil {
			return err
		}
		q.Result = delivery
		return nil
	})
}

func listWebhookDeliveries(ctx context.Context, q *query.ListWebhookDeliveries) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		limit := q.Limit
		if limit <= 0 {
			limit = env.Config.Webhook.DeliveryHistoryLimit
		}
		deliveries := []*entity.WebhookDelivery{}
		err := trx.Select(&deliveries, `
			SELECT `+webhookDeliveryColumns+`
			FROM webhook_deliveries
			WHERE tenant_id = $1 AND webhook_id = $2
			ORDER BY id DESC
			LIMIT $3`, tenant.ID, q.WebhookID, limit)
		if err != nil {
			return err
		}
		q.Result = deliveries
		return nil
	})
}

// cancelPendingWebhookDeliveries marks every still-pending delivery of a
// subscription as cancelled. Once a subscription is disabled the scheduler and
// workers refuse to touch its deliveries, and cancelled rows are never retried.
func cancelPendingWebhookDeliveries(ctx context.Context, c *cmd.CancelPendingWebhookDeliveries) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		_, err := trx.Execute(`
			UPDATE webhook_deliveries
			SET status = $3, next_attempt_at = NULL, updated_at = NOW()
			WHERE tenant_id = $1 AND webhook_id = $2 AND status = $4`,
			tenant.ID, c.WebhookID, enum.DeliveryCancelled, enum.DeliveryPending)
		return err
	})
}
