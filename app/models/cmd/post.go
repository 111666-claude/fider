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

	// ExpectedVersion, when non-nil, opts into an optimistic conditional write:
	// the update only proceeds if posts.version still equals this value.
	ExpectedVersion *int

	Result *entity.Post
}

type SetPostResponse struct {
	Post   *entity.Post
	Text   string
	Status enum.PostStatus

	// ExpectedVersion, when non-nil, makes the status/response write conditional
	// on the post's current revision.
	ExpectedVersion *int
}
