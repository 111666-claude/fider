package query

import (
	"github.com/getfider/fider/app/models/entity"
)

type GetNoteByID struct {
	NoteID int
	// PostID, when set, restricts the lookup to notes on that post
	PostID int

	Result *entity.Note
}

type GetNotesByPost struct {
	Post *entity.Post

	Result []*entity.Note
}
