package cmd

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
)

// SchedulePostStatusChange stores a one-time scheduled status change for a post.
// It fails with app.ErrConflict if the post already has a pending schedule.
type SchedulePostStatusChange struct {
	Post         *entity.Post
	TargetStatus enum.PostStatus
	ResponseText string
	ExecuteAt    time.Time
	RequestedBy  *entity.User

	Result *entity.ScheduledPostStatus
}

// ReplaceScheduledPostStatusChange cancels the current pending schedule (if any) and
// stores a new one in a single operation, so re-scheduling never leaves two timers.
type ReplaceScheduledPostStatusChange struct {
	Post         *entity.Post
	TargetStatus enum.PostStatus
	ResponseText string
	ExecuteAt    time.Time
	RequestedBy  *entity.User

	Result *entity.ScheduledPostStatus
}

// CancelScheduledPostStatus cancels the pending schedule of a post.
// It fails with app.ErrNotFound if the post has no pending schedule.
type CancelScheduledPostStatus struct {
	ScheduleID  int
	TenantID    int
	CancelledBy *entity.User
}

// MarkScheduledPostStatusTerminal records the outcome of a scheduler run. Only a row
// still in 'pending' state is updated, which makes the state transition idempotent:
// concurrent or repeated scheduler runs cannot apply or notify twice.
type MarkScheduledPostStatusTerminal struct {
	ScheduleID     int
	TenantID       int
	Status         string
	ConflictStatus *int
	ErrorMessage   string
}

// ExecuteDueScheduledPostStatus is dispatched by the scheduler job for each due schedule.
// The sqlstore handler performs the whole guarded execution inside one transaction:
// claim the row, re-validate post/tenant, detect manual conflicts, apply the change.
type ExecuteDueScheduledPostStatus struct {
	ScheduleID int
	TenantID   int
	PostID     int

	// Applied is true when the status change was executed.
	Applied bool
	// Post is the post in its post-execution state (nil on conflict/failure before load).
	Post *entity.Post
	// PrevStatus is the status before the change (zero value when not applied).
	PrevStatus enum.PostStatus
	// Operator is the user that originally requested the change (notification author).
	Operator *entity.User
}

// RunDueScheduledPostStatusInTx wraps the guarded execution of one due schedule in its
// own database transaction so one failure cannot poison the shared job transaction or
// the other due schedules processed in the same tick.
type RunDueScheduledPostStatusInTx struct {
	ScheduleID int
	TenantID   int
	PostID     int

	Applied    bool
	Post       *entity.Post
	PrevStatus enum.PostStatus
	Operator   *entity.User
}
