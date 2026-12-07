package cmd

import (
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
)

type AddNewPost struct {
	Title       string
	Description string

	Result *entity.Post
}

type UpdatePost struct {
	Post        *entity.Post
	Title       string
	Description string

	Result *entity.Post
}

type SetPostResponse struct {
	Post   *entity.Post
	Text   string
	Status enum.PostStatus

	// Capacity-aware outcome, populated by the SQL store when the target or
	// previous status is a capped roadmap stage.
	// Admitted is true when the post ended up with the requested stage status.
	Admitted bool
	// Waitlisted is true when the requested stage was full and the post was
	// enqueued on its stable FIFO waitlist instead of entering the stage.
	Waitlisted bool
	// WaitlistPosition is the 1-based position of the post in its stage queue
	// after the transition (0 when the post was not waitlisted).
	WaitlistPosition int
	// Promoted is true when freeing a slot (moving a post out of the stage)
	// caused the head of the waitlist to be auto-admitted.
	Promoted bool
	// PromotedPostID is the post that was promoted from the waitlist.
	PromotedPostID int
}
