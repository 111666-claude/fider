package tasks

import (
	"fmt"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/markdown"
	"github.com/getfider/fider/app/pkg/worker"
)

// NotifyAboutDeclinedPost tells the author their post was declined during
// moderation and that they can appeal. Only the author is notified: the post
// was never public, so there is no one else to tell.
func NotifyAboutDeclinedPost(post *entity.Post) worker.Task {
	return describe("Notify about post declined during moderation", func(c *worker.Context) error {
		title := fmt.Sprintf("Your post **%s** was declined during moderation. You can appeal this decision.", markdown.Escape(post.Title))
		link := fmt.Sprintf("/posts/%d/%s", post.Number, post.Slug)
		return bus.Dispatch(c, &cmd.AddNewNotification{
			User:   post.User,
			Title:  title,
			Link:   link,
			PostID: post.ID,
		})
	})
}

// NotifyAboutNewAppeal tells staff who can moderate that an appeal is waiting for a ruling
func NotifyAboutNewAppeal(appeal *entity.PostAppeal, post *entity.Post) worker.Task {
	return describe("Notify about new appeal", func(c *worker.Context) error {
		users, err := getActiveSubscribers(c, post, enum.NotificationChannelWeb, enum.NotificationEventAwaitingApproval)
		if err != nil {
			return c.Failure(err)
		}

		title := fmt.Sprintf("**%s** appealed the moderation decision on **%s**", markdown.Escape(appeal.User.Name), markdown.Escape(post.Title))
		link := "/admin/moderation"
		for _, user := range users {
			if user.ID == appeal.User.ID || !user.IsCollaborator() {
				continue
			}
			if err := bus.Dispatch(c, &cmd.AddNewNotification{
				User:   user,
				Title:  title,
				Link:   link,
				PostID: post.ID,
			}); err != nil {
				return c.Failure(err)
			}
		}
		return nil
	})
}

// NotifyAboutAppealResolved tells the appellant how their appeal was ruled
func NotifyAboutAppealResolved(appeal *entity.PostAppeal, post *entity.Post) worker.Task {
	return describe("Notify about appeal resolved", func(c *worker.Context) error {
		var title string
		if appeal.Status == enum.AppealApproved {
			title = fmt.Sprintf("Your appeal for **%s** was approved and the post is now published", markdown.Escape(post.Title))
		} else {
			title = fmt.Sprintf("Your appeal for **%s** was reviewed and the moderation decision was upheld", markdown.Escape(post.Title))
		}
		link := fmt.Sprintf("/posts/%d/%s", post.Number, post.Slug)
		return bus.Dispatch(c, &cmd.AddNewNotification{
			User:   appeal.User,
			Title:  title,
			Link:   link,
			PostID: post.ID,
		})
	})
}
