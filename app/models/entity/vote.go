package entity

import (
	"time"
)

// VoteUser represents a user that voted on a post
type VoteUser struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email,omitempty"`
	AvatarURL string `json:"avatarURL,omitempty"`
}

// Vote represents a vote given by a user on a post
type Vote struct {
	User *VoteUser `json:"user"`
	// Points is the number of budget points this vote carries. It is always 1 in
	// tenants that have not enabled the point budget mode.
	Points    int       `json:"points"`
	CreatedAt time.Time `json:"createdAt"`
}

// VoteAllocation is the current user's point allocation on a single post.
type VoteAllocation struct {
	PostID     int    `json:"postId"`
	PostNumber int    `json:"postNumber"`
	Title      string `json:"title"`
	Points     int    `json:"points"`
}

// VoteBudget describes the fixed point budget of the current user on a tenant
// that has enabled point allocation.
type VoteBudget struct {
	// Budget is the tenant's fixed per-user point budget.
	Budget int `json:"budget"`
	// Used is the sum of points currently allocated across posts.
	Used int `json:"used"`
	// Remaining is Budget - Used and is never negative.
	Remaining int `json:"remaining"`
	// Allocations lists every post the user has assigned points to.
	Allocations []*VoteAllocation `json:"allocations"`
}
