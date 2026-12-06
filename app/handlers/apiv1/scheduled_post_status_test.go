package apiv1_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/clock"
	"github.com/getfider/fider/app/pkg/mock"
)

var handlerFrozenNow = time.Date(2026, time.December, 7, 12, 0, 0, 0, time.UTC)

func scheduleBody(target enum.PostStatus, at time.Time) string {
	return fmt.Sprintf(`{ "status": "%s", "text": "roadmap update", "executeAt": %q }`,
		target.Name(), at.Format(time.RFC3339))
}

func TestScheduleStatusChangeHandler_CreatesSchedule(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	post := &entity.Post{ID: 1, Number: 1, Title: "My First Post", Slug: "my-first-post", Status: enum.PostOpen}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = post
		return nil
	})

	var created *cmd.SchedulePostStatusChange
	bus.AddHandler(func(ctx context.Context, c *cmd.SchedulePostStatusChange) error {
		created = c
		c.Result = &entity.ScheduledPostStatus{ID: 55, Status: entity.SchedulePending}
		return nil
	})

	executeAt := handlerFrozenNow.Add(2 * time.Hour)
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", post.Number).
		ExecutePost(apiv1.ScheduleStatusChange(), scheduleBody(enum.PostPlanned, executeAt))

	Expect(code).Equals(http.StatusOK)
	Expect(created).IsNotNil()
	Expect(created.TargetStatus).Equals(enum.PostPlanned)
	Expect(created.ResponseText).Equals("roadmap update")
	Expect(created.ExecuteAt.UTC()).Equals(executeAt.UTC())
	Expect(created.RequestedBy.ID).Equals(mock.JonSnow.ID)
}

func TestScheduleStatusChangeHandler_Unauthorized(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 5).
		ExecutePost(apiv1.ScheduleStatusChange(), scheduleBody(enum.PostPlanned, handlerFrozenNow.Add(time.Hour)))

	Expect(code).Equals(http.StatusForbidden)
}

func TestScheduleStatusChangeHandler_RejectsPastTime(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 5).
		ExecutePost(apiv1.ScheduleStatusChange(), scheduleBody(enum.PostPlanned, handlerFrozenNow.Add(-time.Hour)))

	Expect(code).Equals(http.StatusBadRequest)
}

func TestScheduleStatusChangeHandler_RejectsUnsupportedStatuses(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
		return nil
	})

	// Duplicate and deleted are not schedulable.
	for _, status := range []enum.PostStatus{enum.PostDuplicate, enum.PostDeleted} {
		code, _ := mock.NewServer().
			OnTenant(mock.DemoTenant).
			AsUser(mock.JonSnow).
			AddParam("number", 5).
			ExecutePost(apiv1.ScheduleStatusChange(), scheduleBody(status, handlerFrozenNow.Add(time.Hour)))
		Expect(code).Equals(http.StatusBadRequest)
	}
}

func TestScheduleStatusChangeHandler_ConflictWhenOneAlreadyPending(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
		return nil
	})

	bus.AddHandler(func(ctx context.Context, c *cmd.SchedulePostStatusChange) error {
		return app.ErrConflict
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 5).
		ExecutePost(apiv1.ScheduleStatusChange(), scheduleBody(enum.PostPlanned, handlerFrozenNow.Add(time.Hour)))

	Expect(code).Equals(http.StatusConflict)
}

func TestScheduleStatusChangeHandler_ReplaceUsesReplaceCommand(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
		return nil
	})

	var replaced *cmd.ReplaceScheduledPostStatusChange
	bus.AddHandler(func(ctx context.Context, c *cmd.ReplaceScheduledPostStatusChange) error {
		replaced = c
		c.Result = &entity.ScheduledPostStatus{ID: 56, Status: entity.SchedulePending}
		return nil
	})

	body := fmt.Sprintf(`{ "status": "%s", "text": "x", "executeAt": %q, "replace": true }`,
		enum.PostStarted.Name(), handlerFrozenNow.Add(2*time.Hour).Format(time.RFC3339))
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 5).
		ExecutePost(apiv1.ScheduleStatusChange(), body)

	Expect(code).Equals(http.StatusOK)
	Expect(replaced).IsNotNil()
	Expect(replaced.TargetStatus).Equals(enum.PostStarted)
}

func TestCancelScheduledStatusChangeHandler_Cancels(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(handlerFrozenNow))

	post := &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = post
		return nil
	})

	bus.AddHandler(func(ctx context.Context, q *query.GetScheduledPostStatusByID) error {
		q.Result = &entity.ScheduledPostStatus{ID: 77, PostID: post.ID, Status: entity.SchedulePending}
		return nil
	})

	var cancelled *cmd.CancelScheduledPostStatus
	bus.AddHandler(func(ctx context.Context, c *cmd.CancelScheduledPostStatus) error {
		cancelled = c
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", post.Number).
		AddParam("scheduleId", 77).
		ExecuteDelete(apiv1.CancelScheduledStatusChange())

	Expect(code).Equals(http.StatusOK)
	Expect(cancelled).IsNotNil()
	Expect(cancelled.ScheduleID).Equals(77)
}

func TestCancelScheduledStatusChangeHandler_RejectsScheduleOfAnotherPost(t *testing.T) {
	RegisterT(t)

	post := &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = post
		return nil
	})

	bus.AddHandler(func(ctx context.Context, q *query.GetScheduledPostStatusByID) error {
		// Belongs to a different post.
		q.Result = &entity.ScheduledPostStatus{ID: 77, PostID: 999, Status: entity.SchedulePending}
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", post.Number).
		AddParam("scheduleId", 77).
		ExecuteDelete(apiv1.CancelScheduledStatusChange())

	Expect(code).Equals(http.StatusNotFound)
}

func TestGetScheduledStatusChangesHandler_ListsForPost(t *testing.T) {
	RegisterT(t)

	post := &entity.Post{ID: 1, Number: 5, Status: enum.PostOpen}
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = post
		return nil
	})

	bus.AddHandler(func(ctx context.Context, q *query.ListScheduledPostStatuses) error {
		Expect(q.PostID).Equals(post.ID)
		q.Result = []*entity.ScheduledPostStatus{
			{ID: 1, Status: entity.SchedulePending},
			{ID: 2, Status: entity.ScheduleCompleted},
		}
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", post.Number).
		Execute(apiv1.GetScheduledStatusChanges())

	Expect(code).Equals(http.StatusOK)
}
