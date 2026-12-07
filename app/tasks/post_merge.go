package tasks

import (
	"fmt"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/markdown"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/pkg/webhook"
	"github.com/getfider/fider/app/pkg/worker"
)

// NotifyAboutPostMerged sends exactly one notification round for a successful
// merge: a single in-app notification per active subscriber of the source post
// (excluding the moderator who performed the merge), one email to the email
// subscribers through the existing change_status/duplicate template, and one
// change-status webhook. The notification link always points at the main post.
func NotifyAboutPostMerged(source, target *entity.Post, actor *entity.User, prevStatus enum.PostStatus) worker.Task {
	return describe("Notify about post merge", func(c *worker.Context) error {
		if actor == nil {
			actor = c.User()
		}

		mergeTitle := fmt.Sprintf("**%s** merged **%s** into **%s**",
			markdown.Escape(actor.Name), markdown.Escape(source.Title), markdown.Escape(target.Title))
		mainLink := fmt.Sprintf("/posts/%d/%s", target.Number, target.Slug)

		// In-app notifications: one row per source subscriber, never for the actor.
		users, err := getActiveSubscribers(c, source, enum.NotificationChannelWeb, enum.NotificationEventChangeStatus)
		if err != nil {
			return c.Failure(err)
		}
		for _, user := range users {
			if actor != nil && user.ID == actor.ID {
				continue
			}
			if err := bus.Dispatch(c, &cmd.AddNewNotification{
				User:   user,
				Title:  mergeTitle,
				Link:   mainLink,
				PostID: target.ID,
			}); err != nil {
				return c.Failure(err)
			}
		}

		// Email notification: reuse the duplicate variant of change_status.
		emailUsers, err := getActiveSubscribers(c, source, enum.NotificationChannelEmail, enum.NotificationEventChangeStatus)
		if err != nil {
			return c.Failure(err)
		}

		baseURL := web.BaseURL(c)
		sourceLink := linkWithText(fmt.Sprintf("#%d", source.Number), baseURL, "/posts/%d/%s", source.Number, source.Slug)
		mainLinkHTML := linkWithText(target.Title, baseURL, "/posts/%d/%s", target.Number, target.Slug)

		to := make([]dto.Recipient, 0, len(emailUsers))
		for _, user := range emailUsers {
			if actor != nil && user.ID == actor.ID {
				continue
			}
			to = append(to, dto.NewRecipient(user.Name, user.Email, dto.Props{}))
		}

		tenant := c.Tenant()
		logoURL := web.LogoURL(c)
		props := dto.Props{
			"title":       source.Title,
			"postLink":    sourceLink,
			"siteName":    tenant.Name,
			"content":     "",
			"status":      i18n.T(c, "enum.poststatus.duplicate"),
			"duplicate":   mainLinkHTML,
			"view":        linkWithText(i18n.T(c, "email.subscription.view"), baseURL, "/posts/%d/%s", target.Number, target.Slug),
			"unsubscribe": linkWithText(i18n.T(c, "email.subscription.unsubscribe"), baseURL, "/settings"),
			"change":      linkWithText(i18n.T(c, "email.subscription.change"), baseURL, "/settings"),
			"logo":        logoURL,
		}

		bus.Publish(c, &cmd.SendMail{
			From:         dto.Recipient{Name: actor.Name},
			To:           to,
			TemplateName: "change_status",
			Props:        props,
		})

		webhookProps := webhook.Props{"post_old_status": prevStatus.Name(), "post_merged_into": target.Number}
		webhookProps.SetPost(source, "post", baseURL, true, true)
		webhookProps.SetUser(actor, "author")
		webhookProps.SetTenant(tenant, "tenant", baseURL, logoURL)

		if err := bus.Dispatch(c, &cmd.TriggerWebhooks{
			Type:  enum.WebhookChangeStatus,
			Props: webhookProps,
		}); err != nil {
			return c.Failure(err)
		}

		return nil
	})
}
