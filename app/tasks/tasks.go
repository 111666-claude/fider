package tasks

import (
	"context"
	"fmt"
	"html"
	"slices"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/worker"
)

func describe(name string, job worker.Job) worker.Task {
	return worker.Task{Name: name, Job: job}
}

// link returns an HTML anchor that displays its own URL. The result is
// rendered unescaped in email templates, so the URL is HTML-escaped here.
func link(baseURL, path string, args ...any) string {
	url := html.EscapeString(baseURL + fmt.Sprintf(path, args...))
	return fmt.Sprintf("<a href='%[1]s'>%[1]s</a>", url)
}

// linkWithText returns an HTML anchor with the given plain text as its label.
// The result is rendered unescaped in email templates, so both the URL and the
// text are HTML-escaped here. Callers must pass plain text, not HTML.
func linkWithText(text, baseURL, path string, args ...any) string {
	url := html.EscapeString(baseURL + fmt.Sprintf(path, args...))
	return fmt.Sprintf("<a href='%s'>%s</a>", url, html.EscapeString(text))
}

func getActiveSubscribers(ctx context.Context, post *entity.Post, channel enum.NotificationChannel, event enum.NotificationEvent) ([]*entity.User, error) {
	q := &query.GetActiveSubscribers{
		Number:  post.Number,
		Channel: channel,
		Event:   event,
	}
	err := bus.Dispatch(ctx, q)
	return q.Result, err
}

// audience controls who receives notifications about a post or comment.
// Pending (unapproved) content must only reach staff, who can see it; everyone
// else is notified once it is approved.
type audience struct {
	kind int
	// post is the content the notification is about. It is required to apply
	// tag-scoped moderator permissions to staffOnly audiences and is ignored
	// for the everyone audience.
	post *entity.Post
}

const (
	everyoneKind int = iota
	staffOnlyKind
)

// everyone reaches every active subscriber.
var everyone = audience{kind: everyoneKind}

// staffOnlyFor returns an audience restricted to staff, additionally applying
// each collaborator's tag scope against the post being notified about.
func staffOnlyFor(post *entity.Post) audience {
	return audience{kind: staffOnlyKind, post: post}
}

func audienceFor(approved bool, post *entity.Post) audience {
	if approved {
		return everyone
	}
	return staffOnlyFor(post)
}

// includes reports whether the given user belongs to this audience.
func (a audience) includes(u *entity.User) bool {
	if a.kind != staffOnlyKind {
		return true
	}
	if !u.IsCollaborator() {
		return false
	}
	// Administrators and unscoped collaborators moderate the whole tenant;
	// scoped collaborators only receive staff notifications for posts inside
	// their current tag scope. The check reads the post's live tags, so a tag
	// change between enqueue and delivery is honoured.
	return u.CanModeratePost(a.post)
}

func getSubscribers(ctx context.Context, post *entity.Post, channel enum.NotificationChannel, event enum.NotificationEvent, aud audience) ([]*entity.User, error) {
	users, err := getActiveSubscribers(ctx, post, channel, event)
	return slices.DeleteFunc(users, func(u *entity.User) bool { return !aud.includes(u) }), err
}
