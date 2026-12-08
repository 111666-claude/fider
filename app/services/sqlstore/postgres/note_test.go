package postgres_test

import (
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
)

// promoteAryaToCollaborator turns the demo tenant's visitor into a staff member
// so tests can exercise two staff users on the same tenant
func promoteAryaToCollaborator(t *testing.T) {
	err := bus.Dispatch(jonSnowCtx, &cmd.ChangeUserRole{UserID: aryaStark.ID, Role: enum.RoleCollaborator})
	Expect(err).IsNil()
}

func TestNoteStorage_AddAndListNotes(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()
	promoteAryaToCollaborator(t)

	newPost := &cmd.AddNewPost{Title: "My new post", Description: "with this description"}
	err := bus.Dispatch(jonSnowCtx, newPost)
	Expect(err).IsNil()

	err = bus.Dispatch(jonSnowCtx, &cmd.AddNote{Post: newPost.Result, Content: "Note #1"})
	Expect(err).IsNil()

	err = bus.Dispatch(aryaStarkCtx, &cmd.AddNote{Post: newPost.Result, Content: "Note #2"})
	Expect(err).IsNil()

	notesByPost := &query.GetNotesByPost{Post: newPost.Result}
	err = bus.Dispatch(jonSnowCtx, notesByPost)
	Expect(err).IsNil()
	Expect(notesByPost.Result).HasLen(2)

	Expect(notesByPost.Result[0].Content).Equals("Note #2")
	Expect(notesByPost.Result[0].User.Name).Equals("Arya Stark")
	Expect(notesByPost.Result[1].Content).Equals("Note #1")
	Expect(notesByPost.Result[1].User.Name).Equals("Jon Snow")
}

func TestNoteStorage_AddGetUpdateNote(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()
	promoteAryaToCollaborator(t)

	newPost := &cmd.AddNewPost{Title: "My new post", Description: "with this description"}
	err := bus.Dispatch(jonSnowCtx, newPost)
	Expect(err).IsNil()

	addNote := &cmd.AddNote{Post: newPost.Result, Content: "Note #1"}
	err = bus.Dispatch(jonSnowCtx, addNote)
	Expect(err).IsNil()

	noteByID := &query.GetNoteByID{NoteID: addNote.Result.ID}
	err = bus.Dispatch(jonSnowCtx, noteByID)
	Expect(err).IsNil()

	Expect(noteByID.Result.ID).Equals(addNote.Result.ID)
	Expect(noteByID.Result.Content).Equals("Note #1")
	Expect(noteByID.Result.User.ID).Equals(jonSnow.ID)
	Expect(noteByID.Result.EditedAt).IsNil()
	Expect(noteByID.Result.EditedBy).IsNil()
	createdAt := noteByID.Result.CreatedAt

	// Another staff member edits the note: author and creation time are preserved
	updateNote := &cmd.UpdateNote{NoteID: addNote.Result.ID, Content: "Note #1 with edit"}
	err = bus.Dispatch(aryaStarkCtx, updateNote)
	Expect(err).IsNil()

	err = bus.Dispatch(jonSnowCtx, noteByID)
	Expect(err).IsNil()

	Expect(noteByID.Result.ID).Equals(addNote.Result.ID)
	Expect(noteByID.Result.Content).Equals("Note #1 with edit")
	Expect(noteByID.Result.User.ID).Equals(jonSnow.ID)
	Expect(noteByID.Result.CreatedAt).Equals(createdAt)
	Expect(noteByID.Result.EditedAt).IsNotNil()
	Expect(noteByID.Result.EditedBy.ID).Equals(aryaStark.ID)
}

func TestNoteStorage_DeleteNote(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()
	promoteAryaToCollaborator(t)

	newPost := &cmd.AddNewPost{Title: "My new post", Description: "with this description"}
	err := bus.Dispatch(jonSnowCtx, newPost)
	Expect(err).IsNil()

	addNote := &cmd.AddNote{Post: newPost.Result, Content: "Note #1"}
	err = bus.Dispatch(jonSnowCtx, addNote)
	Expect(err).IsNil()

	err = bus.Dispatch(aryaStarkCtx, &cmd.DeleteNote{NoteID: addNote.Result.ID})
	Expect(err).IsNil()

	// Deleted notes are gone from reads...
	noteByID := &query.GetNoteByID{NoteID: addNote.Result.ID}
	err = bus.Dispatch(jonSnowCtx, noteByID)
	Expect(errors.Cause(err)).Equals(app.ErrNotFound)

	notesByPost := &query.GetNotesByPost{Post: newPost.Result}
	err = bus.Dispatch(jonSnowCtx, notesByPost)
	Expect(err).IsNil()
	Expect(notesByPost.Result).HasLen(0)

	// ...but the row is kept with its author and deletion audit trail
	var row struct {
		UserID      int          `db:"user_id"`
		DeletedByID int          `db:"deleted_by_id"`
		Content     string       `db:"content"`
		DeletedAt   dbx.NullTime `db:"deleted_at"`
	}
	err = trx.Get(&row, "SELECT user_id, deleted_by_id, content, deleted_at FROM notes WHERE id = $1", addNote.Result.ID)
	Expect(err).IsNil()
	Expect(row.UserID).Equals(jonSnow.ID)
	Expect(row.DeletedByID).Equals(aryaStark.ID)
	Expect(row.Content).Equals("Note #1")
	Expect(row.DeletedAt.Valid).IsTrue()
}

func TestNoteStorage_TenantIsolation(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	demoPost := &cmd.AddNewPost{Title: "Demo post", Description: "with this description"}
	err := bus.Dispatch(jonSnowCtx, demoPost)
	Expect(err).IsNil()

	avengersPost := &cmd.AddNewPost{Title: "Avengers post", Description: "with this description"}
	err = bus.Dispatch(tonyStarkCtx, avengersPost)
	Expect(err).IsNil()

	addNote := &cmd.AddNote{Post: demoPost.Result, Content: "Internal demo note"}
	err = bus.Dispatch(jonSnowCtx, addNote)
	Expect(err).IsNil()

	// The note is not visible from another tenant, even by its ID
	noteByID := &query.GetNoteByID{NoteID: addNote.Result.ID}
	err = bus.Dispatch(tonyStarkCtx, noteByID)
	Expect(errors.Cause(err)).Equals(app.ErrNotFound)

	// And the other tenant's post has no notes
	notesByPost := &query.GetNotesByPost{Post: avengersPost.Result}
	err = bus.Dispatch(tonyStarkCtx, notesByPost)
	Expect(err).IsNil()
	Expect(notesByPost.Result).HasLen(0)
}
