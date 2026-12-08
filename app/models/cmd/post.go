package cmd

import (
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
)

type AddNewPost struct {
	Title       string
	Description string
	// CustomFields are validated by the action layer and persisted atomically
	// with the post.
	CustomFields []*PostCustomFieldValue

	Result *entity.Post
}

type UpdatePost struct {
	Post        *entity.Post
	Title       string
	Description string
	// CustomFields are the submitted field values to upsert. Fields omitted from
	// the payload are left untouched, which preserves admin-only historical
	// values when a regular member edits a post.
	CustomFields []*PostCustomFieldValue

	Result *entity.Post
}

type SetPostResponse struct {
	Post   *entity.Post
	Text   string
	Status enum.PostStatus
}
