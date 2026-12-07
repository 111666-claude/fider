package cmd

import (
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
)

// SetRoadmapStageCapacity creates, updates or removes the optional capacity
// of a single roadmap stage. A nil Capacity removes the cap and makes the
// stage unlimited again; any active waitlist is drained into the stage.
type SetRoadmapStageCapacity struct {
	Status   enum.PostStatus
	Capacity *int

	Result *entity.RoadmapStageCapacity
}
