package jobs

import (
	"context"
	"net/url"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/env"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/pkg/worker"
	"github.com/getfider/fider/app/tasks"
)

// dueSchedulesPerRun bounds how many schedules a single job tick processes so a
// backlog cannot block the other cron jobs indefinitely.
const dueSchedulesPerRun = 100

// ScheduledPostStatusJobHandler applies due one-time post status changes.
//
// Idempotency: the actual claim/apply/state-transition happens atomically inside the
// sqlstore handler (row-level FOR UPDATE plus a pending-only UPDATE). This job only
// enumerates due rows and dispatches that handler, so duplicate cron ticks, overlapping
// runs or a process restart between ticks can never apply a change or send a
// notification twice.
type ScheduledPostStatusJobHandler struct {
	// NotificationRunner executes the status-change notification task. Production leaves
	// this nil and the task runs inline on the job's context; tests inject a fake to
	// capture invocations.
	NotificationRunner func(ctx context.Context, tenant *entity.Tenant, operator *entity.User, task worker.Task) error
}

func (h ScheduledPostStatusJobHandler) Schedule() string {
	return "0 * * * * *" // every minute
}

func (h ScheduledPostStatusJobHandler) Run(jobCtx Context) error {
	due := &query.GetDueScheduledPostStatuses{Limit: dueSchedulesPerRun}
	if err := bus.Dispatch(jobCtx, due); err != nil {
		return errors.Wrap(err, "failed to fetch due scheduled post status changes")
	}

	if len(due.Result) == 0 {
		return nil
	}

	log.Debugf(jobCtx, "Processing @{Count} due scheduled post status change(s)", dto.Props{
		"Count": len(due.Result),
	})

	for _, item := range due.Result {
		// Each schedule is processed independently: one bad row must not poison the rest.
		if err := h.processOne(jobCtx, item); err != nil {
			log.Error(jobCtx, errors.Wrap(err, "scheduled status change '%d' failed", item.ID))
		}
	}
	return nil
}

func (h ScheduledPostStatusJobHandler) processOne(jobCtx Context, item *query.DueScheduledPostStatus) error {
	// Each schedule runs in its own dedicated transaction (see the InTx handler), so one
	// bad row rolls back only itself while the rest of the batch still gets processed.
	execution := &cmd.RunDueScheduledPostStatusInTx{
		ScheduleID: item.ID,
		TenantID:   item.TenantID,
		PostID:     item.PostID,
	}
	if err := bus.Dispatch(jobCtx, execution); err != nil {
		return errors.Wrap(err, "failed to execute scheduled status change '%d'", item.ID)
	}

	// Not applied means conflict, validation failure or the row was already processed by
	// another run. In every case: no notification.
	if !execution.Applied {
		log.Debugf(jobCtx, "Scheduled status change '@{ScheduleID}' produced no status change (conflict, failure or duplicate run)", dto.Props{
			"ScheduleID": item.ID,
		})
		return nil
	}

	tenantQ := &query.GetTenantByID{TenantID: item.TenantID}
	if err := bus.Dispatch(jobCtx, tenantQ); err != nil {
		return errors.Wrap(err, "failed to resolve tenant '%d'", item.TenantID)
	}

	task := tasks.NotifyAboutStatusChange(execution.Post, execution.PrevStatus)
	if h.NotificationRunner != nil {
		return h.NotificationRunner(jobCtx, tenantQ.Result, execution.Operator, task)
	}
	return RunNotificationTask(jobCtx, tenantQ.Result, execution.Operator, task)
}

// RunNotificationTask executes a notification task with a fully populated background
// context (tenant, operator, request URL) exactly like the HTTP worker would.
func RunNotificationTask(jobCtx context.Context, tenant *entity.Tenant, operator *entity.User, task worker.Task) error {
	task.OriginContext = BuildNotificationContext(jobCtx, tenant, operator)
	workerCtx := worker.NewContext(context.Background(), "scheduled-post-status", task)
	return task.Job(workerCtx)
}

// BuildNotificationContext assembles the context a notification task expects when it
// runs outside an HTTP request (cron job).
func BuildNotificationContext(parent context.Context, tenant *entity.Tenant, operator *entity.User) context.Context {
	ctx := context.WithValue(parent, app.TenantCtxKey, tenant)
	ctx = context.WithValue(ctx, app.LocaleCtxKey, tenant.Locale)
	if operator != nil {
		ctx = context.WithValue(ctx, app.UserCtxKey, operator)
	}

	// In multi-host mode email links need a request-derived base URL built from the
	// tenant's subdomain; single-host mode ignores this and uses the configured BaseURL.
	if !env.IsSingleHostMode() {
		baseURL := "https://" + tenant.Subdomain + "." + env.Config.HostDomain
		if u, err := url.Parse(baseURL); err == nil {
			ctx = context.WithValue(ctx, app.RequestCtxKey, web.Request{URL: u})
		}
	}
	return ctx
}
