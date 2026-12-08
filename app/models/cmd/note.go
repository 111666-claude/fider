package cmd

import (
	"github.com/getfider/fider/app/models/entity"
)

type AddNote struct {
	Post    *entity.Post
	Content string

	Result *entity.Note
}

type UpdateNote struct {
	NoteID  int
	Content string
}

type DeleteNote struct {
	NoteID int
}
