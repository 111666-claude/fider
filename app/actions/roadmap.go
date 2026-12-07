package actions

import (
	"context"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/validate"
)

// SetRoadmapStageCapacity represents an administrator request to configure the
// optional capacity of a single roadmap stage. A nil Capacity (field absent or
// null in the JSON body) removes the cap and returns the stage to unlimited.
type SetRoadmapStageCapacity struct {
	// Status is the roadmap stage name from the route, e.g. "planned".
	Status string `route:"status"`
	// Capacity is the maximum number of posts the stage may hold. Nil means
	// the stage is unlimited.
	Capacity *int `json:"capacity"`

	// Stage is the parsed status, populated by Validate.
	Stage enum.PostStatus
}

// IsAuthorized returns true if the current user is an administrator.
func (action *SetRoadmapStageCapacity) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil && user.IsAdministrator()
}

// Validate validates the stage name and the optional capacity value.
func (action *SetRoadmapStageCapacity) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	stage, ok := enum.ParseRoadmapStage(action.Status)
	if !ok {
		result.AddFieldFailure("status", "Invalid roadmap stage.")
	} else {
		action.Stage = stage
	}

	if action.Capacity != nil && *action.Capacity < 0 {
		result.AddFieldFailure("capacity", "Capacity must be zero or a positive number.")
	}

	return result
}
