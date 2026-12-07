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
	"github.com/getfider/fider/app/services/email/emailmock"
	"github.com/getfider/fider/app/tasks"
)

// TestNotifyAboutPostMergedTask verifies the merge notification fires exactly
// one round: one in-app notification per source subscriber (excluding the
// acting moderator), one change_status/duplicate email to email subscribers,
// and one change-status webhook. The notification link points at the main post.
func TestNotifyAboutPostMergedTask(t *testing.T) {
	RegisterT(t)
	bus.Init(emailmock.Service{})

	var notifications []*cmd.AddNewNotification
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewNotification) error {
		notifications = append(notifications, c)
		return nil
	})

	bus.AddHandler(func(ctx context.Context, q *query.GetActiveSubscribers) error {
		q.Result = []*entity.User{mock.AryaStark}
		return nil
	})

	var triggerWebhooks *cmd.TriggerWebhooks
	bus.AddHandler(func(ctx context.Context, c *cmd.TriggerWebhooks) error {
		triggerWebhooks = c
		return nil
	})

	source := &entity.Post{
		ID:     2,
		Number: 2,
		Title:  "Old duplicate request",
		Slug:   "old-duplicate-request",
		User:   mock.AryaStark,
		Status: enum.PostDuplicate,
		Response: &entity.PostResponse{
			Text: "",
			User: mock.JonSnow,
			Original: &entity.OriginalPost{
				Number: 1,
				Title:  "Main request",
				Slug:   "main-request",
				Status: enum.PostOpen,
			},
		},
	}
	target := &entity.Post{
		ID:     1,
		Number: 1,
		Title:  "Main request",
		Slug:   "main-request",
		User:   mock.JonSnow,
		Status: enum.PostOpen,
	}

	task := tasks.NotifyAboutPostMerged(source, target, mock.JonSnow, enum.PostOpen)

	err := mock.NewWorker().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		WithBaseURL("http://domain.com").
		Execute(task)

	Expect(err).IsNil()

	// Exactly one in-app notification, to the subscriber (not the actor),
	// linked to the main post.
	Expect(notifications).HasLen(1)
	Expect(notifications[0].User.ID).Equals(mock.AryaStark.ID)
	Expect(notifications[0].PostID).Equals(target.ID)
	Expect(notifications[0].Link).Equals("/posts/1/main-request")
	Expect(notifications[0].Title).ContainsSubstring("merged")

	// One email through the duplicate variant of the status template.
	Expect(emailmock.MessageHistory).HasLen(1)
	Expect(emailmock.MessageHistory[0].TemplateName).Equals("change_status")
	Expect(emailmock.MessageHistory[0].To).HasLen(1)
	Expect(emailmock.MessageHistory[0].To[0].Address).Equals(mock.AryaStark.Email)
	Expect(emailmock.MessageHistory[0].Props["duplicate"]).Equals("<a href='http://domain.com/posts/1/main-request'>Main request</a>")

	// One webhook, tagged as a status change with the merge target.
	Expect(triggerWebhooks).IsNotNil()
	Expect(triggerWebhooks.Type).Equals(enum.WebhookChangeStatus)
	Expect(triggerWebhooks.Props["post_merged_into"]).Equals(1)
}
