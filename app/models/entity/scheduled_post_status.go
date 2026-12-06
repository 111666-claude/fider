package entity

import "time"

// Scheduled post status change lifecycle states.
const (
	// SchedulePending waits for its execute_at to be picked up by the scheduler job.
	SchedulePending = "pending"
	// ScheduleCompleted means the status change was applied and the notification was enqueued.
	ScheduleCompleted = "completed"
	// ScheduleCancelled means a user cancelled it before execution.
	ScheduleCancelled = "cancelled"
	// ScheduleConflict means the post had been manually moved to another status, so the
	// schedule was skipped without overwriting the manual change.
	ScheduleConflict = "conflict"
	// ScheduleFailed means a retriable error happened during execution; the row stays terminal
	// (it is never auto-retried as pending) but the error is recorded for operators.
	ScheduleFailed = "failed"
)

// ScheduledPostStatus is a one-time scheduled status change of a single post.
type ScheduledPostStatus struct {
	ID           int `json:"id"`
	TenantID     int `json:"-"`
	PostID       int `json:"postId"`
	TargetStatus int `json:"targetStatus"`
	// SnapshotStatus is the post's status at scheduling time. A different live status
	// at execution time indicates a manual change and produces a conflict.
	SnapshotStatus int        `json:"snapshotStatus"`
	ResponseText   string     `json:"responseText"`
	ExecuteAt      time.Time  `json:"executeAt"`
	RequestedBy    int        `json:"requestedBy"`
	Status         string     `json:"status"`
	ConflictStatus *int       `json:"conflictStatus,omitempty"`
	ProcessedAt    *time.Time `json:"processedAt,omitempty"`
	ErrorMessage   string     `json:"errorMessage,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`

	// Joined fields, populated when the schedule is read together with its post/operator.
	Post       *Post  `json:"post,omitempty"`
	PostNumber int    `json:"postNumber,omitempty"`
	PostTitle  string `json:"postTitle,omitempty"`
	PostSlug   string `json:"postSlug,omitempty"`
}

// IsTerminal reports whether the schedule has already been processed.
func (s *ScheduledPostStatus) IsTerminal() bool {
	return s.Status != SchedulePending
}
