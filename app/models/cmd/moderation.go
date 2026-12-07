package cmd

import "github.com/getfider/fider/app/models/entity"

type ApprovePost struct {
	PostID int

	// Result is true if the post was pending and is now approved
	Result bool
}

type DeclinePost struct {
	PostID int
}

type ApproveComment struct {
	CommentID int

	// Result is the comment's post ID if the comment was pending and is now approved, otherwise 0
	Result int
}

type DeclineComment struct {
	CommentID int
}

type BulkApproveItems struct {
	PostIDs    []int
	CommentIDs []int
}

type BulkDeclineItems struct {
	PostIDs    []int
	CommentIDs []int
}

type TrustUser struct {
	UserID int
}

// SubmitAppeal files an appeal against a moderation decline.
// It fails with ErrConflict if the post already has an appeal.
type SubmitAppeal struct {
	Post   *entity.Post
	Reason string

	Result *entity.PostAppeal
}

// WithdrawAppeal cancels a pending appeal. Only the appeal's author may withdraw it.
type WithdrawAppeal struct {
	PostID int

	// Result is true if a pending appeal was withdrawn
	Result bool
}

// ResolveAppeal rules on a pending appeal. The ruling is atomic: when two
// moderators rule concurrently, only the first one wins.
type ResolveAppeal struct {
	AppealID int
	Approve  bool

	// Result is true if this call resolved the appeal, false if it was already resolved
	Result bool
}

// RestoreDeclinedPost undoes a moderation decline: the post goes back to open
// and approved. The moderation decline record (moderation_declined_by) is kept.
type RestoreDeclinedPost struct {
	PostID int
}
