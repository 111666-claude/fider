package jobs

import (
	"time"

	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/tasks"
)

// DailyDigestJobHandler runs the user-level daily email digest across all
// tenants. It runs frequently enough that each user's fixed local window is
// processed shortly after it closes; the per-window ledger makes repeated runs
// idempotent and failed sends retryable.
type DailyDigestJobHandler struct {
	// Now overrides the current time (used by deterministic tests). Nil uses
	// time.Now.
	Now func() time.Time
}

func (h DailyDigestJobHandler) Schedule() string {
	// Every 15 minutes at second 0: "second minute hour day month weekday".
	return "0 */15 * * * *"
}

func (h DailyDigestJobHandler) Run(ctx Context) error {
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}

	report, err := tasks.RunDailyDigest(ctx, now)
	if err != nil {
		log.Error(ctx, err)
		return err
	}

	log.Debugf(ctx, "Daily digest job processed @{Windows} window(s), sent @{Emails} email(s) with @{Items} event(s), skipped @{Skipped}, failed @{Failed}", dto.Props{
		"Windows": report.Windows,
		"Emails":  report.Emails,
		"Items":   report.Items,
		"Skipped": report.Skipped,
		"Failed":  report.Failed,
	})

	return nil
}
