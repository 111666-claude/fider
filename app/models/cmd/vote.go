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

type MarkPostAsDuplicate struct {
	Post     *entity.Post
	Original *entity.Post

	// ExpectedVersion, when non-nil, makes the duplicate/status write conditional
	// on the post's current revision.
	ExpectedVersion *int
}
