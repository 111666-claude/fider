package tasks

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/bus"
)

// routeDigestEmailRecipients splits email recipients into users who keep
// per-event email and users who opted into the daily digest. Digest users have
// the event recorded in their window buffer (idempotently) and are removed
// from the immediate email list; their real-time web notifications are handled
// separately and are untouched by this routing.
func routeDigestEmailRecipients(
	ctx context.Context,
	tenantID int,
	post *entity.Post,
	kind enum.DigestEventKind,
	eventKey string,
	actor *entity.User,
	excerpt string,
	eventAt time.Time,
	users []*entity.User,
) []*entity.User {
	if len(users) == 0 {
		return users
	}

	immediate := make([]*entity.User, 0, len(users))
	for _, u := range users {
		if u == nil {
			continue
		}
		if u.DigestEnabled {
			if eventAt.IsZero() {
				eventAt = time.Now()
			}
			actorName := ""
			if actor != nil {
				actorName = actor.Name
			}
			bus.Publish(ctx, &cmd.QueueDigestEvent{
				TenantID:  tenantID,
				UserID:    u.ID,
				PostID:    post.ID,
				EventKind: string(kind),
				EventKey:  eventKey,
				ActorName: actorName,
				Title:     post.Title,
				Excerpt:   excerpt,
				EventAt:   eventAt,
				Timezone:  u.DigestTimezone,
			})
			continue
		}
		immediate = append(immediate, u)
	}
	return immediate
}
