package tasks

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/env"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/i18n"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/pkg/web"
)

// DailyDigestTemplate is the email template name for the daily summary.
const DailyDigestTemplate = "daily_digest"

const digestDateLayout = "2006-01-02"

// DigestReport summarizes one digest job run.
type DigestReport struct {
	// Windows is the number of closed, non-terminal windows processed.
	Windows int
	// Emails is the number of digest emails handed to the mailer successfully.
	Emails int
	// Skipped is the number of windows finalized without email (no visible events).
	Skipped int
	// Failed is the number of windows whose send failed (left retryable).
	Failed int
	// Items is the total number of events included in sent digests.
	Items int
}

// DigestMail is the fully assembled digest email for one user/window.
type DigestMail struct {
	Tenant     *entity.Tenant
	User       *entity.User
	Locale     string
	BaseURL    string
	WindowDate time.Time
	Items      []*dto.DigestItem
	Props      dto.Props
}

// DigestMailer delivers one digest email. A non-nil error marks the window
// delivery as failed so the next job run retries it.
type DigestMailer func(ctx context.Context, mail *DigestMail) error

// DigestOption configures RunDailyDigest.
type DigestOption func(*digestConfig)

type digestConfig struct {
	mailer DigestMailer
}

// WithDigestMailer overrides the default bus-based mailer (used by tests and
// by alternative delivery wiring).
func WithDigestMailer(mailer DigestMailer) DigestOption {
	return func(c *digestConfig) {
		if mailer != nil {
			c.mailer = mailer
		}
	}
}

// RunDailyDigest collects and sends all due daily digest windows as of asOf.
// The window for a user is the local calendar day in their configured IANA
// timezone; a window is only processed once it has closed. The delivery ledger
// makes repeated runs idempotent and keeps failed windows retryable.
func RunDailyDigest(ctx context.Context, asOf time.Time, opts ...DigestOption) (*DigestReport, error) {
	cfg := &digestConfig{mailer: defaultDigestMailer}
	for _, opt := range opts {
		opt(cfg)
	}

	groups := &query.GetDigestWindowGroups{}
	if err := bus.Dispatch(ctx, groups); err != nil {
		return nil, errors.Wrap(err, "failed to list daily digest windows")
	}

	report := &DigestReport{}
	var firstErr error

	for _, window := range groups.Result {
		loc, err := time.LoadLocation(window.Timezone)
		if err != nil || loc == nil {
			loc = time.UTC
		}

		windowStart := digestWindowStart(window.WindowDate, loc)
		windowEnd := windowStart.Add(24 * time.Hour)
		// The fixed daily window must be closed before we send.
		if asOf.Before(windowEnd) {
			continue
		}

		// Terminal ledgers are excluded by the query, but guard anyway so a
		// repeated/concurrent run never sends a second email.
		if window.DeliveryStatus == entity.DigestDeliverySent ||
			window.DeliveryStatus == entity.DigestDeliverySkipped {
			continue
		}

		report.Windows++
		if err := processDigestWindow(ctx, cfg.mailer, window, loc, report); err != nil {
			report.Failed++
			log.Error(ctx, err)
			if markErr := bus.Dispatch(ctx, &cmd.MarkDigestDeliveryFailed{
				TenantID:   window.TenantID,
				UserID:     window.UserID,
				WindowDate: window.WindowDate,
				Error:      err.Error(),
			}); markErr != nil {
				log.Error(ctx, markErr)
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}

	if firstErr != nil {
		return report, firstErr
	}
	return report, nil
}

// digestWindowStart returns midnight in loc for the calendar date carried by
// the scanned window_date (a DATE column scanned at UTC midnight).
func digestWindowStart(windowDate time.Time, loc *time.Location) time.Time {
	return time.Date(windowDate.Year(), windowDate.Month(), windowDate.Day(), 0, 0, 0, 0, loc)
}

func processDigestWindow(ctx context.Context, mailer DigestMailer, window *entity.DigestWindow, loc *time.Location, report *DigestReport) error {
	ensure := &cmd.EnsureDigestDelivery{
		TenantID:   window.TenantID,
		UserID:     window.UserID,
		WindowDate: window.WindowDate,
	}
	if err := bus.Dispatch(ctx, ensure); err != nil {
		return errors.Wrap(err, "failed to ensure digest delivery for user %d", window.UserID)
	}
	if ensure.Result != nil &&
		(ensure.Result.Status == entity.DigestDeliverySent || ensure.Result.Status == entity.DigestDeliverySkipped) {
		return nil
	}

	eventsQ := &query.GetDigestEventsForWindow{
		TenantID:   window.TenantID,
		UserID:     window.UserID,
		WindowDate: window.WindowDate,
	}
	if err := bus.Dispatch(ctx, eventsQ); err != nil {
		return errors.Wrap(err, "failed to load digest events for user %d", window.UserID)
	}

	events := dedupeDigestEvents(eventsQ.Result)
	if len(events) == 0 {
		if err := bus.Dispatch(ctx, &cmd.MarkDigestDeliverySkipped{
			TenantID:   window.TenantID,
			UserID:     window.UserID,
			WindowDate: window.WindowDate,
		}); err != nil {
			return errors.Wrap(err, "failed to skip empty digest window for user %d", window.UserID)
		}
		report.Skipped++
		return nil
	}

	tenant := &entity.Tenant{
		ID:        window.TenantID,
		Name:      window.TenantName,
		Subdomain: window.Subdomain,
		CNAME:     window.CNAME,
		Locale:    window.Locale,
	}
	user := &entity.User{
		ID:    window.UserID,
		Name:  window.UserName,
		Email: window.Email,
		Role:  enum.Role(window.Role),
	}

	baseURL := digestTenantBaseURL(ctx, tenant)
	mailCtx := digestMailContext(ctx, tenant, window.Locale, baseURL)
	windowStart := digestWindowStart(window.WindowDate, loc)

	items := buildDigestItems(mailCtx, events, loc, baseURL)
	props := digestTemplateProps(mailCtx, tenant, windowStart, len(items), items, baseURL)

	mail := &DigestMail{
		Tenant:     tenant,
		User:       user,
		Locale:     window.Locale,
		BaseURL:    baseURL,
		WindowDate: windowStart,
		Items:      items,
		Props:      props,
	}

	if err := mailer(mailCtx, mail); err != nil {
		return errors.Wrap(err, "digest delivery failed for user %d window %s",
			window.UserID, windowStart.Format(digestDateLayout))
	}

	if err := bus.Dispatch(ctx, &cmd.MarkDigestDeliverySent{
		TenantID:   window.TenantID,
		UserID:     window.UserID,
		WindowDate: window.WindowDate,
		EventCount: len(items),
		SentAt:     time.Now(),
	}); err != nil {
		return errors.Wrap(err, "failed to mark digest delivery sent for user %d", window.UserID)
	}

	report.Emails++
	report.Items += len(items)
	return nil
}

// dedupeDigestEvents removes duplicate event keys and returns the events in a
// stable time order (event_at, then id as a deterministic tie-breaker).
func dedupeDigestEvents(events []*entity.DigestEvent) []*entity.DigestEvent {
	seen := make(map[string]bool, len(events))
	unique := make([]*entity.DigestEvent, 0, len(events))
	for _, event := range events {
		key := event.EventKey
		if key == "" {
			key = fmt.Sprintf("%d:%s:%d", event.PostID, event.EventKind, event.ID)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, event)
	}

	sort.SliceStable(unique, func(i, j int) bool {
		if unique[i].EventAt.Equal(unique[j].EventAt) {
			return unique[i].ID < unique[j].ID
		}
		return unique[i].EventAt.Before(unique[j].EventAt)
	})
	return unique
}

func buildDigestItems(ctx context.Context, events []*entity.DigestEvent, loc *time.Location, baseURL string) []*dto.DigestItem {
	items := make([]*dto.DigestItem, 0, len(events))
	for _, event := range events {
		kindLabel := i18n.T(ctx, "email.digest.kind."+event.EventKind)
		items = append(items, &dto.DigestItem{
			Kind:       event.EventKind,
			KindLabel:  kindLabel,
			Title:      event.Title,
			ActorName:  event.ActorName,
			EventAt:    event.EventAt.In(loc),
			PostNumber: event.PostNumber,
			PostSlug:   event.PostSlug,
			URL:        strings.TrimRight(baseURL, "/") + fmt.Sprintf("/posts/%d/%s", event.PostNumber, event.PostSlug),
		})
	}
	return items
}

func digestTemplateProps(ctx context.Context, tenant *entity.Tenant, windowStart time.Time, count int, items []*dto.DigestItem, baseURL string) dto.Props {
	dateLabel := windowStart.Format("January 2, 2006")
	return dto.Props{
		"siteName":      tenant.Name,
		"windowDate":    dateLabel,
		"windowDateISO": windowStart.Format(digestDateLayout),
		"count":         count,
		"items":         items,
		"baseURL":       baseURL,
		"logo":          web.LogoURL(ctx),
		"settingsLink":  linkWithText(i18n.T(ctx, "email.digest.settings"), baseURL, "/settings"),
		"footerNote":    i18n.T(ctx, "email.digest.footer"),
	}
}

// digestMailContext derives a context carrying the recipient tenant, locale and
// a synthetic request so template translation and URL/logo helpers work inside
// the cross-tenant cron job (which has no HTTP request context).
func digestMailContext(ctx context.Context, tenant *entity.Tenant, locale, baseURL string) context.Context {
	mailCtx := context.WithValue(ctx, app.TenantCtxKey, tenant)
	if locale != "" {
		mailCtx = context.WithValue(mailCtx, app.LocaleCtxKey, locale)
	}
	if u, err := url.Parse(baseURL); err == nil && u != nil {
		mailCtx = context.WithValue(mailCtx, app.RequestCtxKey, web.Request{URL: u})
	}
	return mailCtx
}

// digestTenantBaseURL resolves the absolute base URL for a tenant without an
// incoming HTTP request. It mirrors web.TenantBaseURL but derives the scheme
// and port from the configured BASE_URL.
func digestTenantBaseURL(ctx context.Context, tenant *entity.Tenant) string {
	if env.IsSingleHostMode() {
		return strings.TrimRight(env.Config.BaseURL, "/")
	}

	scheme := "https"
	port := ""
	if u, err := url.Parse(env.Config.BaseURL); err == nil && u != nil {
		if u.Scheme != "" {
			scheme = u.Scheme
		}
		if p := u.Port(); p != "" {
			port = ":" + p
		}
	}

	host := tenant.CNAME
	if host == "" {
		host = tenant.Subdomain + "." + env.Config.HostDomain
	}
	return fmt.Sprintf("%s://%s%s", scheme, host, port)
}

// defaultDigestMailer delivers through the same SendMail bus channel as all
// other transactional email, so the configured SMTP/Mailgun/SES provider and
// the test email mock are reused unchanged. A provider panic (e.g. SMTP
// failure) is converted to an error so the ledger can retry the window.
func defaultDigestMailer(ctx context.Context, mail *DigestMail) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.Panicked(r)
		}
	}()

	bus.Publish(ctx, &cmd.SendMail{
		From:         dto.Recipient{Name: mail.Tenant.Name},
		To:           []dto.Recipient{{Name: mail.User.Name, Address: mail.User.Email}},
		TemplateName: DailyDigestTemplate,
		Props:        mail.Props,
	})
	return nil
}
