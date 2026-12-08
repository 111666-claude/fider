package apiv1_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers"
	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/middlewares"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

const secretNoteContent = "INTERNAL-ONLY-NOTE-7f3a9c"

var notePost = &entity.Post{
	ID:          41,
	Number:      7,
	Title:       "The Post",
	Slug:        "the-post",
	Description: "Description of the post",
	CreatedAt:   time.Date(2023, 1, 1, 10, 0, 0, 0, time.UTC),
	User:        &entity.User{ID: 2, Name: "Arya Stark"},
	Status:      enum.PostOpen,
	IsApproved:  true,
}

// registerNoteStubs wires the bus with a post that has two internal notes and
// one public comment. It returns spies for every exit a note must never take.
func registerNoteStubs() (mailSent, webhookFired, notificationAdded *bool) {
	mailSent, webhookFired, notificationAdded = new(bool), new(bool), new(bool)

	notes := []*entity.Note{
		{ID: 1, Content: secretNoteContent + " first", CreatedAt: time.Date(2023, 1, 2, 10, 0, 0, 0, time.UTC), User: mock.JonSnow},
		{ID: 2, Content: secretNoteContent + " second", CreatedAt: time.Date(2023, 1, 3, 10, 0, 0, 0, time.UTC), User: mock.JonSnow},
	}

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		if q.Number == notePost.Number {
			q.Result = notePost
			return nil
		}
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetNotesByPost) error {
		q.Result = notes
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetNoteByID) error {
		for _, n := range notes {
			if n.ID == q.NoteID {
				q.Result = n
				return nil
			}
		}
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNote) error {
		c.Result = &entity.Note{ID: 3, Content: c.Content, User: mock.JonSnow, CreatedAt: time.Now()}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.UpdateNote) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.DeleteNote) error { return nil })

	// The public side of the post: a single approved comment from a subscriber
	bus.AddHandler(func(ctx context.Context, q *query.GetCommentsByPost) error {
		q.Result = []*entity.Comment{
			{ID: 9, Content: "A public comment", CreatedAt: time.Date(2023, 1, 2, 11, 0, 0, 0, time.UTC), User: mock.AryaStark, IsApproved: true},
		}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetCommentByID) error {
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetAssignedTags) error {
		q.Result = []*entity.Tag{}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.SearchPosts) error {
		q.Result = []*entity.Post{notePost}
		return nil
	})

	// Spies on every notification channel
	bus.AddHandler(func(ctx context.Context, c *cmd.SendMail) error {
		*mailSent = true
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.TriggerWebhooks) error {
		*webhookFired = true
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewNotification) error {
		*notificationAdded = true
		return nil
	})

	return mailSent, webhookFired, notificationAdded
}

func TestListNotes_StaffSeesAllNotes(t *testing.T) {
	RegisterT(t)
	registerNoteStubs()

	code, response := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", "7").
		Execute(apiv1.ListNotes())

	Expect(code).Equals(http.StatusOK)
	Expect(strings.Count(response.Body.String(), secretNoteContent)).Equals(2)
}

func TestListNotes_VisitorIsDenied(t *testing.T) {
	RegisterT(t)
	registerNoteStubs()

	// Arya Stark is an external subscriber of the post: she can read its public
	// comments, but the staff-only note routes must reject her
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		Use(middlewares.IsAuthenticated()).
		Use(middlewares.IsAuthorized(enum.RoleCollaborator, enum.RoleAdministrator)).
		AddParam("number", "7").
		Execute(apiv1.ListNotes())

	Expect(code).Equals(http.StatusForbidden)
}

func TestPostNote_StaffCanCreate(t *testing.T) {
	RegisterT(t)
	mailSent, webhookFired, notificationAdded := registerNoteStubs()

	code, response := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", "7").
		ExecutePost(apiv1.PostNote(), `{ "content": "Investigated: duplicates #9812, see https://internal.example/t/42" }`)

	Expect(code).Equals(http.StatusOK)
	Expect(response.Body.String()).ContainsSubstring(`"id"`)

	// Creating a note must not notify anyone: no e-mail, no webhook, no web notification
	Expect(*mailSent).IsFalse()
	Expect(*webhookFired).IsFalse()
	Expect(*notificationAdded).IsFalse()
}

func TestPostNote_VisitorIsDenied(t *testing.T) {
	RegisterT(t)
	registerNoteStubs()

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", "7").
		ExecutePost(apiv1.PostNote(), `{ "content": "sneaky note" }`)

	Expect(code).Equals(http.StatusForbidden)
}

func TestPostNote_FailedSubmissionSendsNoNotification(t *testing.T) {
	RegisterT(t)
	mailSent, webhookFired, notificationAdded := registerNoteStubs()

	addNoteDispatched := false
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNote) error {
		addNoteDispatched = true
		return nil
	})

	// Empty content fails validation
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", "7").
		ExecutePost(apiv1.PostNote(), `{ "content": "" }`)

	Expect(code).Equals(http.StatusBadRequest)
	Expect(addNoteDispatched).IsFalse()
	Expect(*mailSent).IsFalse()
	Expect(*webhookFired).IsFalse()
	Expect(*notificationAdded).IsFalse()
}

func TestUpdateAndDeleteNote_StaffOnly(t *testing.T) {
	RegisterT(t)
	registerNoteStubs()

	// Staff can edit and delete
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", "7").
		AddParam("id", "1").
		ExecutePost(apiv1.UpdateNote(), `{ "content": "edited note" }`)
	Expect(code).Equals(http.StatusOK)

	code, _ = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", "7").
		AddParam("id", "1").
		Execute(apiv1.DeleteNote())
	Expect(code).Equals(http.StatusOK)

	// Visitors can do neither
	code, _ = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", "7").
		AddParam("id", "1").
		ExecutePost(apiv1.UpdateNote(), `{ "content": "edited note" }`)
	Expect(code).Equals(http.StatusForbidden)

	code, _ = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", "7").
		AddParam("id", "1").
		Execute(apiv1.DeleteNote())
	Expect(code).Equals(http.StatusForbidden)
}

func TestNotes_NotExposedThroughPublicExits(t *testing.T) {
	RegisterT(t)
	mailSent, webhookFired, _ := registerNoteStubs()

	notesQueried := false
	bus.AddHandler(func(ctx context.Context, q *query.GetNotesByPost) error {
		notesQueried = true
		return nil
	})

	// Public comments API (also what the external subscriber uses)
	code, response := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", "7").
		Execute(apiv1.ListComments())
	Expect(code).Equals(http.StatusOK)
	Expect(strings.Contains(response.Body.String(), secretNoteContent)).IsFalse()

	// Public single-comment API: note IDs must not resolve as comments
	code, _ = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AddParam("number", "7").
		AddParam("id", "1").
		Execute(apiv1.GetComment())
	Expect(code).Equals(http.StatusNotFound)

	// Public post API
	code, response = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AddParam("number", "7").
		Execute(apiv1.GetPost())
	Expect(code).Equals(http.StatusOK)
	Expect(strings.Contains(response.Body.String(), secretNoteContent)).IsFalse()

	// Atom comment feed
	code, response = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AddParam("path", "7.atom").
		Execute(handlers.CommentFeed())
	Expect(code).Equals(http.StatusOK)
	Expect(strings.Contains(response.Body.String(), secretNoteContent)).IsFalse()

	// Atom global feed
	code, response = mock.NewServer().
		OnTenant(mock.DemoTenant).
		Execute(handlers.GlobalFeed())
	Expect(code).Equals(http.StatusOK)
	Expect(strings.Contains(response.Body.String(), secretNoteContent)).IsFalse()

	// None of the public exits may even ask for notes
	Expect(notesQueried).IsFalse()
	Expect(*mailSent).IsFalse()
	Expect(*webhookFired).IsFalse()
}

func TestNotes_AccessRevokedImmediately(t *testing.T) {
	RegisterT(t)
	registerNoteStubs()

	staffOnly := func(server *mock.Server) *mock.Server {
		return server.
			Use(middlewares.IsAuthenticated()).
			Use(middlewares.IsAuthorized(enum.RoleCollaborator, enum.RoleAdministrator))
	}

	// While Jon is an administrator, the note routes answer
	code, _ := staffOnly(mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow).AddParam("number", "7")).
		Execute(apiv1.ListNotes())
	Expect(code).Equals(http.StatusOK)

	// The moment his staff role is revoked (he leaves the team), the very next
	// request on the same routes is denied — the role is checked on every request
	server := mock.NewServer().OnTenant(mock.DemoTenant)
	mock.JonSnow.Role = enum.RoleVisitor
	code, _ = staffOnly(server.AsUser(mock.JonSnow).AddParam("number", "7")).
		Execute(apiv1.ListNotes())
	Expect(code).Equals(http.StatusForbidden)

	server = mock.NewServer().OnTenant(mock.DemoTenant)
	mock.JonSnow.Role = enum.RoleVisitor
	code, _ = staffOnly(server.AsUser(mock.JonSnow).AddParam("number", "7")).
		ExecutePost(apiv1.PostNote(), `{ "content": "still here?" }`)
	Expect(code).Equals(http.StatusForbidden)
}

func TestPostDetailsPage_NotesOnlyForStaff(t *testing.T) {
	RegisterT(t)
	registerNoteStubs()

	bus.AddHandler(func(ctx context.Context, q *query.UserSubscribedTo) error {
		q.Result = true
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetAllTags) error {
		q.Result = []*entity.Tag{}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.ListPostVotes) error {
		q.Result = []*entity.Vote{}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetAttachments) error {
		q.Result = []string{}
		return nil
	})

	// Staff get the notes embedded in the page
	code, page := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", "7").
		AddParam("slug", "the-post").
		ExecuteAsPage(handlers.PostDetails())
	Expect(code).Equals(http.StatusOK)
	notes, ok := page.Data["notes"].([]any)
	Expect(ok).IsTrue()
	Expect(notes).HasLen(2)

	// The external subscriber gets the same page without any notes
	code, page = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", "7").
		AddParam("slug", "the-post").
		ExecuteAsPage(handlers.PostDetails())
	Expect(code).Equals(http.StatusOK)
	_, hasNotes := page.Data["notes"]
	Expect(hasNotes).IsFalse()
}
