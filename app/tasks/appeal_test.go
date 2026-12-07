package tasks_test

import (
	"context"
	"testing"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
	"github.com/getfider/fider/app/pkg/worker"
	"github.com/getfider/fider/app/services/email/emailmock"
	"github.com/getfider/fider/app/tasks"
)

var appealAuthor = &entity.User{ID: 77, Name: "Appealing Visitor", Email: "appeal@got.com", Role: enum.RoleVisitor}

func appealedPost() *entity.Post {
	return &entity.Post{ID: 2, Number: 2, Title: "Declined idea", Slug: "declined-idea", User: appealAuthor}
}

// appealRun executes the task with JonSnow (staff) and AryaStark (visitor) as potential recipients
func appealRun(task worker.Task) (notified []*entity.User, titles []string) {
	bus.Init(emailmock.Service{})
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewNotification) error {
		notified = append(notified, c.User)
		titles = append(titles, c.Title)
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetActiveSubscribers) error {
		q.Result = []*entity.User{mock.JonSnow, mock.AryaStark}
		return nil
	})

	err := mock.NewWorker().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		WithBaseURL("http://domain.com").
		Execute(task)
	Expect(err).IsNil()
	return notified, titles
}

func TestNotifyAboutDeclinedPost_OnlyTellsAuthor(t *testing.T) {
	RegisterT(t)

	notified, titles := appealRun(tasks.NotifyAboutDeclinedPost(appealedPost()))

	// The post was never public, so only its author is told about the decline
	Expect(notified).Equals([]*entity.User{appealAuthor})
	Expect(titles[0]).ContainsSubstring("was declined during moderation")
	Expect(titles[0]).ContainsSubstring("Declined idea")
}

func TestNotifyAboutNewAppeal_OnlyTellsStaff(t *testing.T) {
	RegisterT(t)

	appeal := &entity.PostAppeal{ID: 1, PostID: 2, Reason: "Please reconsider", Status: enum.AppealPending, User: appealAuthor}
	notified, titles := appealRun(tasks.NotifyAboutNewAppeal(appeal, appealedPost()))

	// Arya is a visitor: appeals only reach staff who can moderate
	Expect(notified).Equals([]*entity.User{mock.JonSnow})
	Expect(titles[0]).ContainsSubstring("Appealing Visitor")
	Expect(titles[0]).ContainsSubstring("Declined idea")
}

func TestNotifyAboutAppealResolved_Approved(t *testing.T) {
	RegisterT(t)

	appeal := &entity.PostAppeal{ID: 1, PostID: 2, Status: enum.AppealApproved, User: appealAuthor}
	notified, titles := appealRun(tasks.NotifyAboutAppealResolved(appeal, appealedPost()))

	Expect(notified).Equals([]*entity.User{appealAuthor})
	Expect(titles[0]).ContainsSubstring("was approved")
}

func TestNotifyAboutAppealResolved_Upheld(t *testing.T) {
	RegisterT(t)

	appeal := &entity.PostAppeal{ID: 1, PostID: 2, Status: enum.AppealUpheld, User: appealAuthor}
	notified, titles := appealRun(tasks.NotifyAboutAppealResolved(appeal, appealedPost()))

	Expect(notified).Equals([]*entity.User{appealAuthor})
	Expect(titles[0]).ContainsSubstring("was upheld")
}
