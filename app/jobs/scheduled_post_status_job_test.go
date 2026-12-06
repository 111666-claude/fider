package jobs_test

import (
	"context"
	"sync"
	"testing"

	"github.com/getfider/fider/app/jobs"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/worker"
)

// fakeNotificationRunner counts notification task executions so tests can prove the
// scheduler never enqueues a notification twice.
func fakeNotificationRunner(calls *int, mu *sync.Mutex) func(ctx context.Context, tenant *entity.Tenant, operator *entity.User, task worker.Task) error {
	return func(ctx context.Context, tenant *entity.Tenant, operator *entity.User, task worker.Task) error {
		mu.Lock()
		*calls++
		mu.Unlock()
		return nil
	}
}

func TestScheduledPostStatusJob_Schedule_IsCorrect(t *testing.T) {
	RegisterT(t)

	handler := jobs.ScheduledPostStatusJobHandler{}
	Expect(handler.Schedule()).Equals("0 * * * * *")
}

func TestScheduledPostStatusJob_NotifiesOncePerAppliedChange(t *testing.T) {
	RegisterT(t)

	dueItems := []*query.DueScheduledPostStatus{
		{ID: 1, TenantID: 10, PostID: 100},
		{ID: 2, TenantID: 10, PostID: 200},
	}
	bus.AddHandler(func(ctx context.Context, q *query.GetDueScheduledPostStatuses) error {
		q.Result = dueItems
		return nil
	})

	bus.AddHandler(func(ctx context.Context, c *cmd.RunDueScheduledPostStatusInTx) error {
		// Both rows apply on this run.
		c.Applied = true
		c.Post = &entity.Post{ID: c.PostID, Number: c.PostID, Title: "post", Status: enum.PostPlanned}
		c.PrevStatus = enum.PostOpen
		c.Operator = &entity.User{ID: 7, Name: "Jon Snow"}
		return nil
	})

	bus.AddHandler(func(ctx context.Context, q *query.GetTenantByID) error {
		q.Result = &entity.Tenant{ID: q.TenantID, Name: "Demo", Subdomain: "demo"}
		return nil
	})

	var (
		mu    sync.Mutex
		calls int
	)
	handler := jobs.ScheduledPostStatusJobHandler{
		NotificationRunner: fakeNotificationRunner(&calls, &mu),
	}
	Expect(handler.Run(jobs.Context{Context: context.Background()})).IsNil()

	mu.Lock()
	Expect(calls).Equals(2)
	mu.Unlock()
}

func TestScheduledPostStatusJob_ConflictOrFailureSendsNoNotification(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetDueScheduledPostStatuses) error {
		q.Result = []*query.DueScheduledPostStatus{
			{ID: 3, TenantID: 10, PostID: 300},
		}
		return nil
	})

	bus.AddHandler(func(ctx context.Context, c *cmd.RunDueScheduledPostStatusInTx) error {
		// The store detected a manual conflict: nothing applied, no notification.
		c.Applied = false
		return nil
	})

	var (
		mu    sync.Mutex
		calls int
	)
	handler := jobs.ScheduledPostStatusJobHandler{
		NotificationRunner: fakeNotificationRunner(&calls, &mu),
	}
	Expect(handler.Run(jobs.Context{Context: context.Background()})).IsNil()

	mu.Lock()
	Expect(calls).Equals(0)
	mu.Unlock()
}

// TestScheduledPostStatusJob_TwoRunsNeverNotifyTwice mirrors the restart/duplicate-tick
// scenario: the first scheduler run applies and notifies; on the second run the store's
// idempotency guard reports the schedule as already processed (not applied).
func TestScheduledPostStatusJob_TwoRunsNeverNotifyTwice(t *testing.T) {
	RegisterT(t)

	const scheduleID = 9
	appliedOnce := false

	bus.AddHandler(func(ctx context.Context, q *query.GetDueScheduledPostStatuses) error {
		// Both runs still list the row; the guard lives in the execute handler.
		q.Result = []*query.DueScheduledPostStatus{
			{ID: scheduleID, TenantID: 10, PostID: 900},
		}
		return nil
	})

	bus.AddHandler(func(ctx context.Context, c *cmd.RunDueScheduledPostStatusInTx) error {
		if !appliedOnce {
			appliedOnce = true
			c.Applied = true
			c.Post = &entity.Post{ID: c.PostID, Number: 9, Title: "post", Status: enum.PostPlanned}
			c.PrevStatus = enum.PostOpen
			c.Operator = &entity.User{ID: 7, Name: "Jon Snow"}
			return nil
		}
		// Second run: row already terminal, store returns without applying.
		c.Applied = false
		return nil
	})

	bus.AddHandler(func(ctx context.Context, q *query.GetTenantByID) error {
		q.Result = &entity.Tenant{ID: q.TenantID, Name: "Demo", Subdomain: "demo"}
		return nil
	})

	var (
		mu    sync.Mutex
		calls int
	)
	handler := jobs.ScheduledPostStatusJobHandler{
		NotificationRunner: fakeNotificationRunner(&calls, &mu),
	}
	jobCtx := jobs.Context{Context: context.Background()}

	Expect(handler.Run(jobCtx)).IsNil()
	Expect(handler.Run(jobCtx)).IsNil()

	mu.Lock()
	Expect(calls).Equals(1)
	mu.Unlock()
}

func TestScheduledPostStatusJob_NoDueRowsIsNoop(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetDueScheduledPostStatuses) error {
		q.Result = []*query.DueScheduledPostStatus{}
		return nil
	})

	var (
		mu    sync.Mutex
		calls int
	)
	handler := jobs.ScheduledPostStatusJobHandler{
		NotificationRunner: fakeNotificationRunner(&calls, &mu),
	}
	Expect(handler.Run(jobs.Context{Context: context.Background()})).IsNil()

	mu.Lock()
	Expect(calls).Equals(0)
	mu.Unlock()
}
