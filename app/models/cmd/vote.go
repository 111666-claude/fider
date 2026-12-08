package cmd

import (
	"github.com/getfider/fider/app/models/entity"
)

type AddVote struct {
	Post *entity.Post
	User *entity.User
}

type RemoveVote struct {
	Post *entity.Post
	User *entity.User
}

// SetVotePoints creates, updates or removes the current user's point allocation
// on a post for a tenant with the point budget mode enabled.
//
// Points is the desired total allocation for the post: a positive value upserts
// the allocation (replacing any previous amount), while 0 deletes it and releases
// all points assigned to that post. The service enforces the tenant budget under
// a per-user lock so concurrent requests can never push the total over the budget.
type SetVotePoints struct {
	Post   *entity.Post
	User   *entity.User
	Points int

	// Result holds the user's budget state after the allocation was applied.
	Result *entity.VoteBudget
}

type MarkPostAsDuplicate struct {
	Post     *entity.Post
	Original *entity.Post
}
