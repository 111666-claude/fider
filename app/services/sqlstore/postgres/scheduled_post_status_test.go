package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/clock"
	"github.com/getfider/fider/app/pkg/errors"

	. "github.com/getfider/fider/app/pkg/assert"
)

// fixedNow is the frozen clock used by every timing assertion in this file. All due
// selection and execution timing is driven by clock.Now(), so tests are deterministic
// regardless of the wall clock.
var fixedNow = time.Date(2026, time.December, 7, 12, 0, 0, 0, time.UTC)

// setupScheduledTest prepares the database and freezes the clock for one test.
func setupScheduledTest(t *testing.T) context.Context {
	t.Helper()
	ctx := SetupDatabaseTest(t)
	t.Cleanup(TeardownDatabaseTest)
	t.Cleanup(clock.Freeze(fixedNow))
	return ctx
}

func createPostForSchedule(t *testing.T, title string) *entity.Post {
	t.Helper()
	newPost := &cmd.AddNewPost{Title: title, Description: "scheduled status change test"}
	Expect(bus.Dispatch(jonSnowCtx, newPost)).IsNil()
	return newPost.Result
}

func scheduleChangeFor(post *entity.Post, target enum.PostStatus, executeAt time.Time) *cmd.SchedulePostStatusChange {
	return &cmd.SchedulePostStatusChange{
		Post:         post,
		TargetStatus: target,
		ResponseText: "scheduled response",
		ExecuteAt:    executeAt,
		RequestedBy:  jonSnow,
	}
}

func TestScheduledPostStatus_ScheduleStoresSnapshotAndPendingState(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post awaiting roadmap change")
	executeAt := fixedNow.Add(2 * time.Hour)

	create := scheduleChangeFor(post, enum.PostPlanned, executeAt)
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	Expect(create.Result.Status).Equals(entity.SchedulePending)
	Expect(create.Result.TenantID).Equals(demoTenant.ID)
	Expect(create.Result.PostID).Equals(post.ID)
	Expect(create.Result.TargetStatus).Equals(int(enum.PostPlanned))
	Expect(create.Result.SnapshotStatus).Equals(int(enum.PostOpen))
	Expect(create.Result.RequestedBy).Equals(jonSnow.ID)
	Expect(create.Result.ExecuteAt.UTC()).Equals(executeAt.UTC())

	// It is readable back through the pending query.
	pending := &query.GetPendingScheduledPostStatus{PostID: post.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, pending)).IsNil()
	Expect(pending.Result.ID).Equals(create.Result.ID)
}

func TestScheduledPostStatus_DuplicateScheduleConflictsInsteadOfStacking(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post with one timer")
	first := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(time.Hour))
	Expect(bus.Dispatch(jonSnowCtx, first)).IsNil()

	// A second schedule on the same post must surface a conflict, not silently stack.
	second := scheduleChangeFor(post, enum.PostStarted, fixedNow.Add(2*time.Hour))
	err := bus.Dispatch(jonSnowCtx, second)
	Expect(errors.Cause(err)).Equals(app.ErrConflict)

	// Only one pending row exists.
	list := &query.ListScheduledPostStatuses{TenantID: demoTenant.ID, PostID: post.ID}
	Expect(bus.Dispatch(demoTenantCtx, list)).IsNil()
	pendingCount := 0
	for _, s := range list.Result {
		if s.Status == entity.SchedulePending {
			pendingCount++
		}
	}
	Expect(pendingCount).Equals(1)

	// Replace mode cancels the old timer and installs the new one atomically.
	replace := &cmd.ReplaceScheduledPostStatusChange{
		Post:         post,
		TargetStatus: enum.PostStarted,
		ResponseText: "rescheduled",
		ExecuteAt:    fixedNow.Add(3 * time.Hour),
		RequestedBy:  jonSnow,
	}
	Expect(bus.Dispatch(jonSnowCtx, replace)).IsNil()
	Expect(replace.Result.TargetStatus).Equals(int(enum.PostStarted))

	pendingReplace := &query.GetPendingScheduledPostStatus{PostID: post.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, pendingReplace)).IsNil()
	Expect(pendingReplace.Result.ID).Equals(replace.Result.ID)
}

func TestScheduledPostStatus_CancelBeforeExecution(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post to cancel")
	create := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(time.Hour))
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	Expect(bus.Dispatch(jonSnowCtx, &cmd.CancelScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, CancelledBy: jonSnow,
	})).IsNil()

	// Pending lookup now misses.
	pending := &query.GetPendingScheduledPostStatus{PostID: post.ID, TenantID: demoTenant.ID}
	Expect(errors.Cause(bus.Dispatch(demoTenantCtx, pending))).Equals(app.ErrNotFound)

	// Cancelling twice reports not found rather than re-transitioning.
	err := bus.Dispatch(jonSnowCtx, &cmd.CancelScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, CancelledBy: jonSnow,
	})
	Expect(errors.Cause(err)).Equals(app.ErrNotFound)

	// The post itself was never touched.
	getPost := &query.GetPostByID{PostID: post.ID}
	Expect(bus.Dispatch(demoTenantCtx, getPost)).IsNil()
	Expect(getPost.Result.Status).Equals(enum.PostOpen)
}

func TestScheduledPostStatus_ExecutionAppliesChangeAndCompletesOnce(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post executed on time")
	create := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(-time.Minute))
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	// It shows up as due.
	due := &query.GetDueScheduledPostStatuses{Limit: 10}
	Expect(bus.Dispatch(demoTenantCtx, due)).IsNil()
	found := false
	for _, d := range due.Result {
		if d.ID == create.Result.ID {
			found = true
		}
	}
	Expect(found).IsTrue()

	// First run applies the change.
	exec := &cmd.ExecuteDueScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, PostID: post.ID,
	}
	Expect(bus.Dispatch(jonSnowCtx, exec)).IsNil()
	Expect(exec.Applied).IsTrue()
	Expect(exec.PrevStatus).Equals(enum.PostOpen)
	Expect(exec.Post.Status).Equals(enum.PostPlanned)
	Expect(exec.Operator.ID).Equals(jonSnow.ID)

	// The row is terminal/completed and no longer due.
	byID := &query.GetScheduledPostStatusByID{ScheduleID: create.Result.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, byID)).IsNil()
	Expect(byID.Result.Status).Equals(entity.ScheduleCompleted)
	Expect(byID.Result.ProcessedAt).IsNotNil()

	due = &query.GetDueScheduledPostStatuses{Limit: 10}
	Expect(bus.Dispatch(demoTenantCtx, due)).IsNil()
	for _, d := range due.Result {
		Expect(d.ID).NotEquals(create.Result.ID)
	}

	// Second run (duplicate scheduling tick or process restart) is a no-op: Applied stays
	// false, which means the job will not enqueue a second notification.
	execAgain := &cmd.ExecuteDueScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, PostID: post.ID,
	}
	Expect(bus.Dispatch(jonSnowCtx, execAgain)).IsNil()
	Expect(execAgain.Applied).IsFalse()
	Expect(execAgain.Post).IsNil()

	// Final post status is unchanged.
	getPost := &query.GetPostByID{PostID: post.ID}
	Expect(bus.Dispatch(demoTenantCtx, getPost)).IsNil()
	Expect(getPost.Result.Status).Equals(enum.PostPlanned)
	Expect(getPost.Result.Response.Text).Equals("scheduled response")
}

func TestScheduledPostStatus_ManualChangeFirstProducesExplicitConflict(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post changed by a human first")
	create := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(-time.Minute))
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	// A staff member manually moves the post to a different status before execution.
	manual := &cmd.SetPostResponse{
		Post: post, Text: "manual decision", Status: enum.PostDeclined,
	}
	Expect(bus.Dispatch(jonSnowCtx, manual)).IsNil()
	Expect(post.Status).Equals(enum.PostDeclined)

	// The scheduler runs and must detect the conflict rather than overwrite the manual call.
	exec := &cmd.ExecuteDueScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, PostID: post.ID,
	}
	Expect(bus.Dispatch(jonSnowCtx, exec)).IsNil()
	Expect(exec.Applied).IsFalse()

	byID := &query.GetScheduledPostStatusByID{ScheduleID: create.Result.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, byID)).IsNil()
	Expect(byID.Result.Status).Equals(entity.ScheduleConflict)
	Expect(byID.Result.ConflictStatus).IsNotNil()
	Expect(*byID.Result.ConflictStatus).Equals(int(enum.PostDeclined))

	// The manual status and response are preserved untouched.
	getPost := &query.GetPostByID{PostID: post.ID}
	Expect(bus.Dispatch(demoTenantCtx, getPost)).IsNil()
	Expect(getPost.Result.Status).Equals(enum.PostDeclined)
	Expect(getPost.Result.Response.Text).Equals("manual decision")
}

func TestScheduledPostStatus_FutureScheduleIsNotDue(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post scheduled for later")
	create := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(24*time.Hour))
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	due := &query.GetDueScheduledPostStatuses{Limit: 10}
	Expect(bus.Dispatch(demoTenantCtx, due)).IsNil()
	for _, d := range due.Result {
		Expect(d.ID).NotEquals(create.Result.ID)
	}

	// Running the executor early must not apply anything.
	exec := &cmd.ExecuteDueScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, PostID: post.ID,
	}
	Expect(bus.Dispatch(jonSnowCtx, exec)).IsNil()
	Expect(exec.Applied).IsFalse()
}

func TestScheduledPostStatus_TenantIsolation(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Demo tenant post")
	create := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(time.Hour))
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	// Another tenant cannot see or mark the schedule.
	err := bus.Dispatch(avengersTenantCtx, &cmd.MarkScheduledPostStatusTerminal{
		ScheduleID: create.Result.ID, TenantID: avengersTenant.ID, Status: entity.ScheduleCancelled,
	})
	Expect(errors.Cause(err)).Equals(app.ErrNotFound)

	byID := &query.GetScheduledPostStatusByID{ScheduleID: create.Result.ID, TenantID: avengersTenant.ID}
	Expect(errors.Cause(bus.Dispatch(avengersTenantCtx, byID))).Equals(app.ErrNotFound)

	// It remains pending on its own tenant.
	pending := &query.GetPendingScheduledPostStatus{PostID: post.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, pending)).IsNil()
	Expect(pending.Result.ID).Equals(create.Result.ID)
}

func TestScheduledPostStatus_OperatorWithoutStaffRoleFailsValidation(t *testing.T) {
	setupScheduledTest(t)

	post := createPostForSchedule(t, "Post whose operator lost rights")
	create := scheduleChangeFor(post, enum.PostPlanned, fixedNow.Add(-time.Minute))
	Expect(bus.Dispatch(jonSnowCtx, create)).IsNil()

	// Demote the operator to a regular visitor.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.ChangeUserRole{UserID: jonSnow.ID, Role: enum.RoleVisitor})).IsNil()

	exec := &cmd.ExecuteDueScheduledPostStatus{
		ScheduleID: create.Result.ID, TenantID: demoTenant.ID, PostID: post.ID,
	}
	Expect(bus.Dispatch(jonSnowCtx, exec)).IsNil()
	Expect(exec.Applied).IsFalse()

	byID := &query.GetScheduledPostStatusByID{ScheduleID: create.Result.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, byID)).IsNil()
	Expect(byID.Result.Status).Equals(entity.ScheduleFailed)
	Expect(byID.Result.ErrorMessage).ContainsSubstring("staff permissions")

	// The post stays in its original status.
	getPost := &query.GetPostByID{PostID: post.ID}
	Expect(bus.Dispatch(demoTenantCtx, getPost)).IsNil()
	Expect(getPost.Result.Status).Equals(enum.PostOpen)
}
