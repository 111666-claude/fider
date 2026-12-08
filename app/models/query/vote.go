package query

import "github.com/getfider/fider/app/models/entity"

type ListPostVotes struct {
	PostID       int
	Limit        int
	IncludeEmail bool

	Result []*entity.Vote
}

// GetMyVoteBudget returns the current user's fixed point budget and all of their
// allocations. It is only meaningful for tenants with VotePointsBudget > 0.
type GetMyVoteBudget struct {
	Result *entity.VoteBudget
}
