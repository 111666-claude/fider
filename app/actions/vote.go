package actions

import (
	"context"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/pkg/validate"
)

// SetVotePoints is the input model for assigning a fixed number of budget points
// to a post. The route is only reachable by authenticated members; the service
// layer enforces the tenant budget and the per-user concurrency invariant.
type SetVotePoints struct {
	Number int `route:"number"`
	// Points is the desired total allocation on the post. 0 removes the allocation.
	Points *int `json:"points"`
}

// IsAuthorized returns true for any authenticated user (the route group already
// requires authentication).
func (action *SetVotePoints) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil
}

// Validate checks the shape of the request; the budget ceiling itself is enforced
// atomically by the SQL store under a per-user lock.
func (action *SetVotePoints) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()
	if action.Points == nil {
		result.AddFieldFailure("points", "points is required.")
		return result
	}
	if *action.Points < 0 {
		result.AddFieldFailure("points", "points must be a non-negative integer.")
	}
	if *action.Points > MaxVotePointsBudget {
		result.AddFieldFailure("points", "points must not exceed the maximum budget.")
	}
	return result
}
