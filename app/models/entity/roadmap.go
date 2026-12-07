package entity

import (
	"time"

	"github.com/getfider/fider/app/models/enum"
)

// RoadmapStageCapacity is the optional commitment limit of a single roadmap
// stage (a post status such as planned). A nil Capacity means the stage is
// unlimited and behaves exactly like before capacities existed.
type RoadmapStageCapacity struct {
	ID        int             `json:"id"`
	TenantID  int             `json:"tenantId"`
	Status    enum.PostStatus `json:"status"`
	Capacity  *int            `json:"capacity"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`

	// Occupied is the number of posts currently in the stage (read model).
	Occupied int `json:"occupied,omitempty"`
	// Waiting is the number of posts currently on the stage waitlist (read model).
	Waiting int `json:"waiting,omitempty"`
}

// PostWaitlistEntry is a feedback post waiting for a free slot in a capped
// roadmap stage. Entries are ordered by EnqueuedAt then ID (stable FIFO).
type PostWaitlistEntry struct {
	ID         int             `json:"id"`
	TenantID   int             `json:"tenantId"`
	PostID     int             `json:"postId"`
	Stage      enum.PostStatus `json:"stage"`
	EnqueuedAt time.Time       `json:"enqueuedAt"`
	PromotedAt *time.Time      `json:"promotedAt,omitempty"`
	Position   int             `json:"position,omitempty"`

	// Post is the joined feedback post, populated for API responses.
	Post *Post `json:"post,omitempty"`
}
