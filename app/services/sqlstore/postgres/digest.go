package postgres

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/lib/pq"
)

// digestDateLayout is the canonical DATE encoding used for window_date params.
const digestDateLayout = "2006-01-02"

// queueDigestEvent is a bus listener: notification tasks publish one event per
// digest-enabled email recipient. The write is idempotent via the unique
// (tenant, user, event_key) constraint.
func queueDigestEvent(ctx context.Context, c *cmd.QueueDigestEvent) {
	if err := insertDigestEvent(ctx, c); err != nil {
		log.Error(ctx, errors.Wrap(err, "failed to queue daily digest event for user %d", c.UserID))
	}
}

func insertDigestEvent(ctx context.Context, c *cmd.QueueDigestEvent) error {
	loc := time.UTC
	if c.Timezone != "" {
		if loaded, err := time.LoadLocation(c.Timezone); err == nil {
			loc = loaded
		}
	}

	eventAt := c.EventAt
	if eventAt.IsZero() {
		eventAt = time.Now()
	}
	eventAt = eventAt.UTC()
	local := eventAt.In(loc)
	windowDate := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)

	trx, err := dbx.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to open transaction")
	}
	defer func() { _ = trx.Rollback() }()

	_, err = trx.Execute(`
		INSERT INTO digest_events
			(tenant_id, user_id, post_id, event_kind, event_key, actor_name, title, excerpt, event_at, window_date)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::date)
		ON CONFLICT (tenant_id, user_id, event_key) DO NOTHING
	`,
		c.TenantID, c.UserID, c.PostID, c.EventKind, c.EventKey,
		c.ActorName, c.Title, c.Excerpt, eventAt, windowDate.Format(digestDateLayout),
	)
	if err != nil {
		return errors.Wrap(err, "failed to insert digest event")
	}

	if err = trx.Commit(); err != nil {
		return errors.Wrap(err, "failed commit transaction")
	}
	return nil
}

func getDigestWindowGroups(ctx context.Context, q *query.GetDigestWindowGroups) error {
	return withDigestTx(ctx, func(trx *dbx.Trx) error {
		q.Result = make([]*entity.DigestWindow, 0)
		return trx.Select(&q.Result, `
			SELECT
				u.tenant_id AS tenant_id,
				t.name      AS tenant_name,
				t.subdomain AS subdomain,
				COALESCE(t.cname, '') AS cname,
				COALESCE(t.locale, 'en') AS locale,
				u.id        AS user_id,
				u.name      AS user_name,
				u.email     AS email,
				u.role      AS role,
				COALESCE(dtz.value, 'UTC') AS timezone,
				de.window_date AS window_date,
				COUNT(de.id) AS event_count,
				COALESCE(dd.status, '') AS delivery_status,
				COALESCE(dd.attempts, 0) AS attempts
			FROM users u
			INNER JOIN tenants t ON t.id = u.tenant_id
			INNER JOIN user_settings ds
				ON ds.user_id = u.id AND ds.tenant_id = u.tenant_id
				AND ds.key = $1 AND ds.value = '1'
			INNER JOIN digest_events de
				ON de.user_id = u.id AND de.tenant_id = u.tenant_id
			LEFT JOIN user_settings dtz
				ON dtz.user_id = u.id AND dtz.tenant_id = u.tenant_id
				AND dtz.key = $2
			LEFT JOIN digest_deliveries dd
				ON dd.user_id = de.user_id AND dd.tenant_id = de.tenant_id
				AND dd.window_date = de.window_date
			WHERE u.status = $3
				AND u.email <> ''
				AND u.email_supressed_at IS NULL
				AND (dd.status IS NULL OR dd.status IN ($4, $5))
			GROUP BY
				u.tenant_id, t.name, t.subdomain, t.cname, t.locale,
				u.id, u.name, u.email, u.role, dtz.value,
				de.window_date, dd.status, dd.attempts
			ORDER BY u.id, de.window_date
		`, enum.DigestSettingEnabled, enum.DigestSettingTimezone, enum.UserActive,
			entity.DigestDeliveryPending, entity.DigestDeliveryFailed)
	})
}

func getDigestEventsForWindow(ctx context.Context, q *query.GetDigestEventsForWindow) error {
	return withDigestTx(ctx, func(trx *dbx.Trx) error {
		q.Result = make([]*entity.DigestEvent, 0)
		return trx.Select(&q.Result, `
			SELECT
				de.id, de.tenant_id, de.user_id, de.post_id, de.event_kind, de.event_key,
				de.actor_name, de.title, de.excerpt, de.event_at, de.window_date,
				p.number      AS post_number,
				p.slug        AS post_slug,
				p.status      AS post_status,
				p.is_approved AS is_approved,
				p.user_id     AS post_user_id
			FROM digest_events de
			INNER JOIN posts p ON p.id = de.post_id AND p.tenant_id = de.tenant_id
			INNER JOIN users u ON u.id = de.user_id AND u.tenant_id = de.tenant_id
			WHERE de.tenant_id = $1
				AND de.user_id = $2
				AND de.window_date = $3::date
				AND u.status = $4
				AND u.email_supressed_at IS NULL
				AND EXISTS (
					SELECT 1 FROM user_settings ds
					WHERE ds.user_id = u.id AND ds.tenant_id = u.tenant_id
						AND ds.key = $5 AND ds.value = '1'
				)
				AND p.status <> $6
				AND (
					p.is_approved = true
					OR u.role = ANY($7)
					OR p.user_id = u.id
				)
				AND NOT EXISTS (
					SELECT 1 FROM post_subscribers ps
					WHERE ps.user_id = u.id AND ps.post_id = p.id
						AND ps.tenant_id = u.tenant_id AND ps.status = $8
				)
			ORDER BY de.event_at ASC, de.id ASC
		`,
			q.TenantID, q.UserID, q.WindowDate.Format(digestDateLayout),
			enum.UserActive, enum.DigestSettingEnabled,
			enum.PostDeleted,
			pq.Array([]enum.Role{enum.RoleCollaborator, enum.RoleAdministrator}),
			enum.SubscriberInactive,
		)
	})
}

func ensureDigestDelivery(ctx context.Context, c *cmd.EnsureDigestDelivery) error {
	return withDigestTx(ctx, func(trx *dbx.Trx) error {
		date := c.WindowDate.Format(digestDateLayout)

		_, err := trx.Execute(`
			INSERT INTO digest_deliveries (tenant_id, user_id, window_date, status, attempts)
			VALUES ($1, $2, $3::date, $4, 0)
			ON CONFLICT (tenant_id, user_id, window_date) DO NOTHING
		`, c.TenantID, c.UserID, date, entity.DigestDeliveryPending)
		if err != nil {
			return errors.Wrap(err, "failed to ensure digest delivery")
		}

		delivery := &entity.DigestDelivery{}
		err = trx.Get(delivery, `
			SELECT id, tenant_id, user_id, window_date, status, attempts,
			       event_count, last_error, updated_at
			FROM digest_deliveries
			WHERE tenant_id = $1 AND user_id = $2 AND window_date = $3::date
		`, c.TenantID, c.UserID, date)
		if err != nil {
			return errors.Wrap(err, "failed to get digest delivery")
		}

		c.Result = delivery
		return nil
	})
}

func markDigestDeliverySent(ctx context.Context, c *cmd.MarkDigestDeliverySent) error {
	return withDigestTx(ctx, func(trx *dbx.Trx) error {
		_, err := trx.Execute(`
			UPDATE digest_deliveries
			SET status = $4, attempts = attempts + 1, event_count = $5,
			    last_error = '', sent_at = $6, updated_at = NOW()
			WHERE tenant_id = $1 AND user_id = $2 AND window_date = $3::date
		`, c.TenantID, c.UserID, c.WindowDate.Format(digestDateLayout),
			entity.DigestDeliverySent, c.EventCount, c.SentAt)
		if err != nil {
			return errors.Wrap(err, "failed to mark digest delivery as sent")
		}
		return nil
	})
}

func markDigestDeliverySkipped(ctx context.Context, c *cmd.MarkDigestDeliverySkipped) error {
	return withDigestTx(ctx, func(trx *dbx.Trx) error {
		_, err := trx.Execute(`
			UPDATE digest_deliveries
			SET status = $4, attempts = attempts + 1, updated_at = NOW()
			WHERE tenant_id = $1 AND user_id = $2 AND window_date = $3::date
		`, c.TenantID, c.UserID, c.WindowDate.Format(digestDateLayout),
			entity.DigestDeliverySkipped)
		if err != nil {
			return errors.Wrap(err, "failed to mark digest delivery as skipped")
		}
		return nil
	})
}

func markDigestDeliveryFailed(ctx context.Context, c *cmd.MarkDigestDeliveryFailed) error {
	return withDigestTx(ctx, func(trx *dbx.Trx) error {
		_, err := trx.Execute(`
			UPDATE digest_deliveries
			SET status = $4, attempts = attempts + 1, last_error = $5, updated_at = NOW()
			WHERE tenant_id = $1 AND user_id = $2 AND window_date = $3::date
		`, c.TenantID, c.UserID, c.WindowDate.Format(digestDateLayout),
			entity.DigestDeliveryFailed, c.Error)
		if err != nil {
			return errors.Wrap(err, "failed to mark digest delivery as failed")
		}
		return nil
	})
}

// withDigestTx runs fn in its own committed transaction. Digest processing is
// a cross-tenant batch job with per-window isolation, so it must not join the
// caller's transaction (which is owned by the cron job wrapper).
func withDigestTx(ctx context.Context, fn func(trx *dbx.Trx) error) error {
	trx, err := dbx.BeginTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to open transaction")
	}

	if err := fn(trx); err != nil {
		_ = trx.Rollback()
		return err
	}

	if err := trx.Commit(); err != nil {
		return errors.Wrap(err, "failed commit transaction")
	}
	return nil
}

// registerDigestHandlers is called from Service.Init.
func registerDigestHandlers() {
	bus.AddListener(queueDigestEvent)
	bus.AddHandler(getDigestWindowGroups)
	bus.AddHandler(getDigestEventsForWindow)
	bus.AddHandler(ensureDigestDelivery)
	bus.AddHandler(markDigestDeliverySent)
	bus.AddHandler(markDigestDeliverySkipped)
	bus.AddHandler(markDigestDeliveryFailed)
}
