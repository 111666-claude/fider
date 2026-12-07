package query

import (
	"github.com/getfider/fider/app/models/entity"
)

type GetCommentByID struct {
	CommentID int
	// PostID, when set, restricts the lookup to comments on that post
	PostID int

	Result *entity.Comment

	// ResultPostID is the comment's parent post ID, always populated by the
	// store so callers that only have the comment ID can resolve its post
	// (e.g. for tag-scope moderation checks).
	ResultPostID int
}

type GetCommentsByPost struct {
	Post *entity.Post

	Result []*entity.Comment
}
