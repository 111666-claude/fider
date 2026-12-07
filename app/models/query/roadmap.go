package query

import (
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
)

// GetRoadmapStageCapacities returns every configured roadmap stage capacity
// for the current tenant, including occupied and waiting counts.
type GetRoadmapStageCapacities struct {
	Result []*entity.RoadmapStageCapacity
}

// GetRoadmapWaitlist returns the active waitlist of a single roadmap stage,
// in stable FIFO order (enqueued_at, id).
type GetRoadmapWaitlist struct {
	Status enum.PostStatus

	Result []*entity.PostWaitlistEntry
}
