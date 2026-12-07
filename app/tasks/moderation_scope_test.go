package tasks_test

import (
	"context"
	"testing"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
	"github.com/getfider/fider/app/services/email/emailmock"
	"github.com/getfider/fider/app/tasks"
)

// scopedPaymentMod is a collaborator limited to the "payment" tag.
var scopedPaymentMod = &entity.User{
	ID: 50, Name: "Payment Mod", Email: "pay@got.com",
	Tenant:             mock.DemoTenant,
	Role:               enum.RoleCollaborator,
	Status:             enum.UserActive,
	ModerationTagIDs:   []int{10},
	ModerationTagSlugs: []string{"payment"},
}

// runAwaitingApproval returns web/email recipients for a pending post, with the
// administrator, an unscoped collaborator and a scoped collaborator subscribed.
func runAwaitingApproval(t *testing.T, post *entity.Post) (notified []*entity.User, emailed []dto.Recipient) {
	RegisterT(t)
	bus.Init(emailmock.Service{})

	unscopedMod := &entity.User{ID: 51, Name: "Full Mod", Email: "full@got.com", Role: enum.RoleCollaborator, Status: enum.UserActive}

	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewNotification) error {
		notified = append(notified, c.User)
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.AddMentionNotification) error { return nil })
	bus.AddHandler(func(ctx context.Context, q *query.GetMentionNotifications) error { return nil })
	bus.AddHandler(func(ctx context.Context, q *query.GetActiveSubscribers) error {
		q.Result = []*entity.User{mock.JonSnow, unscopedMod, scopedPaymentMod, mock.AryaStark}
		return nil
	})

	err := mock.NewWorker().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		WithBaseURL("http://domain.com").
		Execute(tasks.NotifyAboutNewPost(post))
	Expect(err).IsNil()

	for _, m := range emailmock.MessageHistory {
		emailed = append(emailed, m.To...)
	}
	return notified, emailed
}

func containsUser(users []*entity.User, id int) bool {
	for _, u := range users {
		if u.ID == id {
			return true
		}
	}
	return false
}

// TestAwaitingApproval_ScopedModeratorOnlyNotifiedInScope proves staff
// notifications follow the tag scope: the payment-scoped moderator is notified
// about a payment post but not a logistics post. The visitor never receives
// awaiting-approval notifications in either case.
func TestAwaitingApproval_ScopedModeratorOnlyNotifiedInScope(t *testing.T) {
	t.Run("payment post reaches the scoped moderator", func(t *testing.T) {
		RegisterT(t)
		post := pendingPost()
		post.Tags = []string{"payment"}
		notified, emailed := runAwaitingApproval(t, post)

		Expect(containsUser(notified, scopedPaymentMod.ID)).IsTrue()
		Expect(containsUser(notified, mock.AryaStark.ID)).IsFalse()
		Expect(containsEmail(emailed, scopedPaymentMod.Email)).IsTrue()
	})

	t.Run("logistics post is hidden from the scoped moderator", func(t *testing.T) {
		RegisterT(t)
		post := pendingPost()
		post.Tags = []string{"logistics"}
		notified, emailed := runAwaitingApproval(t, post)

		Expect(containsUser(notified, scopedPaymentMod.ID)).IsFalse()
		Expect(containsEmail(emailed, scopedPaymentMod.Email)).IsFalse()
		// Administrator and unscoped collaborator still receive it.
		Expect(containsUser(notified, mock.JonSnow.ID)).IsTrue()
	})
}

func containsEmail(recipients []dto.Recipient, address string) bool {
	for _, r := range recipients {
		if r.Address == address {
			return true
		}
	}
	return false
}
