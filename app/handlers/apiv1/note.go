package apiv1

import (
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/web"
)

// The note handlers below are registered on staff-only routes. Internal notes
// never leave the tenant: no notification, e-mail, Atom feed or webhook is
// emitted for them, on success or on failure, so nothing is enqueued here.

// ListNotes returns a list of all internal notes of a post
func ListNotes() web.HandlerFunc {
	return func(c *web.Context) error {
		number, err := c.ParamAsInt("number")
		if err != nil {
			return c.NotFound()
		}

		getPost := &query.GetPostByNumber{Number: number}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		getNotes := &query.GetNotesByPost{Post: getPost.Result}
		if err := bus.Dispatch(c, getNotes); err != nil {
			return c.Failure(err)
		}

		return c.Ok(getNotes.Result)
	}
}

// PostNote creates a new internal note on given post
func PostNote() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.AddNote)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		getPost := &query.GetPostByNumber{Number: action.Number}
		if err := bus.Dispatch(c, getPost); err != nil {
			return c.Failure(err)
		}

		addNote := &cmd.AddNote{
			Post:    getPost.Result,
			Content: action.Content,
		}
		if err := bus.Dispatch(c, addNote); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{
			"id": addNote.Result.ID,
		})
	}
}

// UpdateNote changes an existing internal note with new content
func UpdateNote() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.EditNote)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		if err := bus.Dispatch(c, &cmd.UpdateNote{
			NoteID:  action.ID,
			Content: action.Content,
		}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}

// DeleteNote deletes an existing internal note by its ID
func DeleteNote() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.DeleteNote)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		if err := bus.Dispatch(c, &cmd.DeleteNote{
			NoteID: action.NoteID,
		}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(web.Map{})
	}
}
