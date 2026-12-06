package query

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
)

// GetPendingScheduledPostStatus returns the pending schedule of a post, if any.
type GetPendingScheduledPostStatus struct {
	PostID   int
	TenantID int

	Result *entity.ScheduledPostStatus
}

// GetScheduledPostStatusByID returns a schedule by ID, scoped to the tenant.
type GetScheduledPostStatusByID struct {
	ScheduleID int
	TenantID   int

	Result *entity.ScheduledPostStatus
}

// DueScheduledPostStatus is one due schedule row returned to the scheduler job,
// across all tenants (the job itself runs without a tenant context).
type DueScheduledPostStatus struct {
	ID        int       `db:"id"`
	TenantID  int       `db:"tenant_id"`
	PostID    int       `db:"post_id"`
	ExecuteAt time.Time `db:"execute_at"`
}

// GetDueScheduledPostStatuses returns pending schedules whose execute_at has passed,
// oldest first, limited to keep a single job run bounded.
type GetDueScheduledPostStatuses struct {
	Limit int

	Result []*DueScheduledPostStatus
}

// ListScheduledPostStatuses returns the schedules (pending first, then most recent)
// for a tenant, optionally restricted to a single post.
type ListScheduledPostStatuses struct {
	TenantID int
	PostID   int // 0 means all posts

	Result []*entity.ScheduledPostStatus
}
