package postgres_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getfider/fider/app/jobs"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/rand"
	"github.com/getfider/fider/app/services/email"
	"github.com/getfider/fider/app/services/email/emailmock"
	"github.com/getfider/fider/app/services/sqlstore/postgres"
	"github.com/getfider/fider/app/tasks"
)

// digestFixture is an isolated tenant + digest-enabled user for acceptance
// tests. All rows are removed on cleanup so the shared test database stays
// clean for the rest of the package suite.
type digestFixture struct {
	tenantID int
	userID   int
	email    string
	suffix   string
}

func setupDigestFixture(t *testing.T, timezone string) *digestFixture {
	t.Helper()
	RegisterT(t)
	bus.Reset()
	bus.Init(postgres.Service{}, emailmock.Service{})

	suffix := rand.StringNumeric(8)
	f := &digestFixture{suffix: suffix, email: "digest-" + suffix + "@example.com"}

	f.tenantID = digestMustID(t, `
		INSERT INTO tenants (name, subdomain, created_at, cname, invitation, welcome_message, welcome_header,
			status, is_private, custom_css, logo_bkey, locale, is_email_auth_allowed, is_feed_enabled,
			prevent_indexing, is_moderation_enabled, is_pro)
		VALUES ($1, $2, now(), '', '', '', '', 1, false, '', '', 'en', true, true, false, false, false)
		RETURNING id`, "Digest "+suffix, "digest"+suffix)

	f.userID = digestMustID(t, `
		INSERT INTO users (name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey)
		VALUES ($1, $2, $3, now(), 3, 1, 2, '')
		RETURNING id`, "Digest User "+suffix, f.email, f.tenantID)

	digestMustExec(t, `
		INSERT INTO user_settings (tenant_id, user_id, key, value) VALUES
			($1, $2, 'digest_enabled', '1'),
			($1, $2, 'digest_timezone', $3)`, f.tenantID, f.userID, timezone)

	t.Cleanup(func() {
		_, _ = dbx.Connection().Exec("DELETE FROM digest_deliveries WHERE tenant_id = $1", f.tenantID)
		_, _ = dbx.Connection().Exec("DELETE FROM digest_events WHERE tenant_id = $1", f.tenantID)
		_, _ = dbx.Connection().Exec("DELETE FROM posts WHERE tenant_id = $1", f.tenantID)
		_, _ = dbx.Connection().Exec("DELETE FROM user_settings WHERE tenant_id = $1", f.tenantID)
		_, _ = dbx.Connection().Exec("DELETE FROM users WHERE tenant_id = $1", f.tenantID)
		_, _ = dbx.Connection().Exec("DELETE FROM tenants WHERE id = $1", f.tenantID)
	})

	return f
}

func (f *digestFixture) createPost(t *testing.T, number int, title string) int {
	t.Helper()
	slug := "digest-post-" + f.suffix + "-" + strconv.Itoa(number)
	return digestMustID(t, `
		INSERT INTO posts (title, slug, number, description, tenant_id, user_id, created_at, status, is_approved, language)
		VALUES ($1, $2, $3, 'digest description', $4, $5, now(), 0, true, 'en')
		RETURNING id`, title, slug, number, f.tenantID, f.userID)
}

func (f *digestFixture) queueEvent(t *testing.T, postID int, key, kind string, at time.Time, title string) {
	t.Helper()
	bus.Publish(context.Background(), &cmd.QueueDigestEvent{
		TenantID:  f.tenantID,
		UserID:    f.userID,
		PostID:    postID,
		EventKind: kind,
		EventKey:  key,
		ActorName: "Digest Author",
		Title:     title,
		EventAt:   at,
		Timezone:  "UTC",
	})
}

type digestLedgerRow struct {
	WindowDate string
	Status     string
	Attempts   int
	EventCount int
}

func (f *digestFixture) ledger(t *testing.T) []digestLedgerRow {
	t.Helper()
	rows, err := dbx.Connection().Query(`
		SELECT window_date::text, status, attempts, event_count
		FROM digest_deliveries
		WHERE tenant_id = $1 AND user_id = $2
		ORDER BY window_date`, f.tenantID, f.userID)
	if err != nil {
		t.Fatalf("query ledger: %v", err)
	}
	defer func() { _ = rows.Close() }()

	result := make([]digestLedgerRow, 0)
	for rows.Next() {
		var r digestLedgerRow
		if err := rows.Scan(&r.WindowDate, &r.Status, &r.Attempts, &r.EventCount); err != nil {
			t.Fatalf("scan ledger: %v", err)
		}
		result = append(result, r)
	}
	return result
}

func digestMustExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := dbx.Connection().Exec(query, args...); err != nil {
		t.Fatalf("setup exec failed: %v\nSQL: %s", err, query)
	}
}

func digestMustID(t *testing.T, query string, args ...any) int {
	t.Helper()
	var id int
	if err := dbx.Connection().QueryRow(query, args...).Scan(&id); err != nil {
		t.Fatalf("setup query failed: %v\nSQL: %s", err, query)
	}
	return id
}

func digestEmails() []*emailmock.HistoryItem {
	result := make([]*emailmock.HistoryItem, 0)
	for _, m := range emailmock.MessageHistory {
		if m.TemplateName == tasks.DailyDigestTemplate {
			result = append(result, m)
		}
	}
	return result
}

func digestItemTitles(m *emailmock.HistoryItem) []string {
	items, ok := m.Props["items"].([]*dto.DigestItem)
	if !ok {
		return nil
	}
	titles := make([]string, 0, len(items))
	for _, item := range items {
		titles = append(titles, item.Title)
	}
	return titles
}

// TestDailyDigestAcceptance_CrossMidnightTwoRunsRevocation is the end-to-end
// scenario from the task spec: five fixed events crossing midnight (with one
// duplicate ingestion), one permission revocation (a post deleted before
// the send), and two job runs. It verifies the exact email set per window and
// the email count (one per closed window, never duplicated on the second run).
func TestDailyDigestAcceptance_CrossMidnightTwoRunsRevocation(t *testing.T) {
	f := setupDigestFixture(t, "UTC")

	// Five fixed events spanning the UTC midnight between 2026-01-19 and
	// 2026-01-20. The second event is published twice under the same key to
	// prove ingestion dedup.
	day1Late := time.Date(2026, 1, 19, 23, 40, 0, 0, time.UTC)
	day1Last := time.Date(2026, 1, 19, 23, 55, 0, 0, time.UTC)
	day2First := time.Date(2026, 1, 20, 0, 5, 0, 0, time.UTC)
	day2Mid := time.Date(2026, 1, 20, 0, 20, 0, 0, time.UTC)
	day2Late := time.Date(2026, 1, 20, 1, 0, 0, 0, time.UTC)

	title1 := "Event One before midnight " + f.suffix
	title2 := "Event Two late night " + f.suffix
	title3 := "REVOKED Event Three after midnight " + f.suffix
	title4 := "Event Four after midnight " + f.suffix
	title5 := "Event Five early morning " + f.suffix

	p1 := f.createPost(t, 9101, title1)
	p2 := f.createPost(t, 9102, title2)
	p3 := f.createPost(t, 9103, title3)
	p4 := f.createPost(t, 9104, title4)
	p5 := f.createPost(t, 9105, title5)

	f.queueEvent(t, p1, "accept:evt-1", string(enum.DigestEventNewPost), day1Late, title1)
	f.queueEvent(t, p2, "accept:evt-2", string(enum.DigestEventNewComment), day1Last, title2)
	f.queueEvent(t, p2, "accept:evt-2", string(enum.DigestEventNewComment), day1Last, title2) // duplicate
	f.queueEvent(t, p3, "accept:evt-3", string(enum.DigestEventNewComment), day2First, title3)
	f.queueEvent(t, p4, "accept:evt-4", string(enum.DigestEventMention), day2Mid, title4)
	f.queueEvent(t, p5, "accept:evt-5", string(enum.DigestEventStatusChanged), day2Late, title5)

	// Six publishes, five unique event keys.
	var eventCount int
	Expect(dbx.Connection().QueryRow(
		"SELECT COUNT(*) FROM digest_events WHERE tenant_id = $1 AND user_id = $2",
		f.tenantID, f.userID).Scan(&eventCount)).IsNil()
	Expect(eventCount).Equals(5)

	// One revocation: the post behind evt-3 becomes invisible (deleted) before
	// the window is processed. Its content must never reach the digest email.
	digestMustExec(t, "UPDATE posts SET status = 6 WHERE id = $1", p3)

	// Both calendar windows are closed at this fixed clock.
	fixedNow := time.Date(2026, 1, 21, 2, 0, 0, 0, time.UTC)
	handler := jobs.DailyDigestJobHandler{Now: func() time.Time { return fixedNow }}

	// ---- First task run: sends one digest per closed window ----
	err := handler.Run(jobs.Context{Context: context.Background()})
	Expect(err).IsNil()

	emails := digestEmails()
	Expect(len(emails)).Equals(2)

	byDate := map[string]*emailmock.HistoryItem{}
	for _, m := range emails {
		Expect(len(m.To)).Equals(1)
		Expect(m.To[0].Address).Equals(f.email)
		date, _ := m.Props["windowDateISO"].(string)
		byDate[date] = m
	}

	w19, ok19 := byDate["2026-01-19"]
	w20, ok20 := byDate["2026-01-20"]
	Expect(ok19).IsTrue()
	Expect(ok20).IsTrue()

	// Window Jan 19: the two pre-midnight events, time-sorted (23:40 -> 23:55).
	Expect(digestItemTitles(w19)).Equals([]string{title1, title2})

	// Window Jan 20: evt-3 revoked and filtered; evt-4 (00:20) before evt-5 (01:00).
	Expect(digestItemTitles(w20)).Equals([]string{title4, title5})

	// The revoked title must not appear in either rendered email body, and the
	// expected titles must be present in the rendered HTML.
	for _, m := range emails {
		msg := email.RenderMessage(context.Background(), tasks.DailyDigestTemplate, email.NoReply, m.Props)
		Expect(strings.Contains(msg.Body, title3)).IsFalse()
		Expect(strings.Contains(msg.Body, title1) || strings.Contains(msg.Body, title4)).IsTrue()
	}

	// Ledger: both windows sent exactly once with the filtered event counts.
	ledger := f.ledger(t)
	Expect(len(ledger)).Equals(2)
	Expect(ledger[0]).Equals(digestLedgerRow{WindowDate: "2026-01-19", Status: "sent", Attempts: 1, EventCount: 2})
	Expect(ledger[1]).Equals(digestLedgerRow{WindowDate: "2026-01-20", Status: "sent", Attempts: 1, EventCount: 2})

	// ---- Second task run: repeated execution must not send another email ----
	err = handler.Run(jobs.Context{Context: context.Background()})
	Expect(err).IsNil()
	Expect(len(digestEmails())).Equals(2)

	// Ledger attempts stay at one (terminal rows are not processed again).
	ledgerAfter := f.ledger(t)
	Expect(len(ledgerAfter)).Equals(2)
	Expect(ledgerAfter[0].Attempts).Equals(1)
	Expect(ledgerAfter[1].Attempts).Equals(1)
}

// TestDailyDigest_RetryFailedSend verifies that a failed delivery leaves the
// window retryable and the next run sends exactly one email; a further run
// is a no-op.
func TestDailyDigest_RetryFailedSend(t *testing.T) {
	f := setupDigestFixture(t, "UTC")

	at1 := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	at2 := time.Date(2026, 2, 1, 11, 0, 0, 0, time.UTC)
	titleA := "Retry Event A " + f.suffix
	titleB := "Retry Event B " + f.suffix
	pA := f.createPost(t, 9201, titleA)
	pB := f.createPost(t, 9202, titleB)
	f.queueEvent(t, pA, "retry:evt-a", string(enum.DigestEventNewPost), at1, titleA)
	f.queueEvent(t, pB, "retry:evt-b", string(enum.DigestEventNewComment), at2, titleB)

	now := time.Date(2026, 2, 2, 1, 0, 0, 0, time.UTC)

	calls := 0
	delivered := make([]string, 0)
	mailer := func(_ context.Context, mail *tasks.DigestMail) error {
		calls++
		if calls == 1 {
			return context.DeadlineExceeded
		}
		for _, item := range mail.Items {
			delivered = append(delivered, item.Title)
		}
		return nil
	}

	// First run: mailer fails -> report marks the window failed.
	report1, err := tasks.RunDailyDigest(context.Background(), now, tasks.WithDigestMailer(mailer))
	Expect(err).IsNotNil()
	Expect(report1.Failed).Equals(1)
	Expect(report1.Emails).Equals(0)

	ledger := f.ledger(t)
	Expect(len(ledger)).Equals(1)
	Expect(ledger[0].Status).Equals("failed")
	Expect(ledger[0].Attempts).Equals(1)

	// Second run: retry succeeds and sends the single digest with both events.
	report2, err := tasks.RunDailyDigest(context.Background(), now, tasks.WithDigestMailer(mailer))
	Expect(err).IsNil()
	Expect(report2.Emails).Equals(1)
	Expect(calls).Equals(2)
	Expect(delivered).Equals([]string{titleA, titleB})

	ledger = f.ledger(t)
	Expect(ledger[0].Status).Equals("sent")
	Expect(ledger[0].Attempts).Equals(2)
	Expect(ledger[0].EventCount).Equals(2)

	// Third run: terminal window is skipped, no further mailer call.
	report3, err := tasks.RunDailyDigest(context.Background(), now, tasks.WithDigestMailer(mailer))
	Expect(err).IsNil()
	Expect(report3.Emails).Equals(0)
	Expect(calls).Equals(2)
}

// TestDailyDigest_UnsubscribeFiltersPost verifies that an explicit per-post
// unsubscribe (inactive subscriber row) removes that post's events at send
// time even though they were collected earlier.
func TestDailyDigest_UnsubscribeFiltersPost(t *testing.T) {
	f := setupDigestFixture(t, "UTC")

	at := time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC)
	keptTitle := "Kept Event " + f.suffix
	unsubTitle := "Unsubscribed Event " + f.suffix
	pKept := f.createPost(t, 9301, keptTitle)
	pUnsub := f.createPost(t, 9302, unsubTitle)
	f.queueEvent(t, pKept, "unsub:kept", string(enum.DigestEventNewComment), at, keptTitle)
	f.queueEvent(t, pUnsub, "unsub:gone", string(enum.DigestEventNewComment), at.Add(time.Minute), unsubTitle)

	// The user had an active subscription to pUnsub and then unsubscribed
	// (removeSubscriber upserts the row to status = SubscriberInactive = 0).
	digestMustExec(t, `
		INSERT INTO post_subscribers (tenant_id, user_id, post_id, created_at, updated_at, status)
		VALUES ($1, $2, $3, now(), now(), 0)
		ON CONFLICT (user_id, post_id) DO UPDATE SET status = 0, updated_at = now()`,
		f.tenantID, f.userID, pUnsub)

	now := time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC)
	report, err := tasks.RunDailyDigest(context.Background(), now)
	Expect(err).IsNil()
	Expect(report.Emails).Equals(1)

	emails := digestEmails()
	Expect(len(emails)).Equals(1)
	Expect(digestItemTitles(emails[0])).Equals([]string{keptTitle})

	msg := email.RenderMessage(context.Background(), tasks.DailyDigestTemplate, email.NoReply, emails[0].Props)
	Expect(strings.Contains(msg.Body, unsubTitle)).IsFalse()
}

// TestDailyDigest_TenantDeletionTearsDownDigestTables verifies the ordered
// tenant deletion removes digest_events/digest_deliveries before users/posts
// and the tenant row, so the new foreign keys cannot block tenant deletion.
func TestDailyDigest_TenantDeletionTearsDownDigestTables(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post := &cmd.AddNewPost{Title: "Digest tenant deletion post", Description: "body"}
	Expect(bus.Dispatch(jonSnowCtx, post)).IsNil()

	_, err := trx.Execute(`
		INSERT INTO digest_events (tenant_id, user_id, post_id, event_kind, event_key, actor_name, title, event_at, window_date)
		VALUES ($1, $2, $3, 'new_post', 'tenant-delete:evt', 'Jon Snow', 'Digest tenant deletion post', now(), '2026-01-19')`,
		demoTenant.ID, jonSnow.ID, post.Result.ID)
	Expect(err).IsNil()

	_, err = trx.Execute(`
		INSERT INTO digest_deliveries (tenant_id, user_id, window_date, status, attempts, event_count)
		VALUES ($1, $2, '2026-01-19', 'sent', 1, 1)`,
		demoTenant.ID, jonSnow.ID)
	Expect(err).IsNil()

	err = bus.Dispatch(demoTenantCtx, &cmd.DeleteTenant{TenantID: demoTenant.ID})
	Expect(err).IsNil()

	var eventsLeft, deliveriesLeft int
	Expect(trx.Scalar(&eventsLeft, "SELECT COUNT(*) FROM digest_events WHERE tenant_id = $1", demoTenant.ID)).IsNil()
	Expect(trx.Scalar(&deliveriesLeft, "SELECT COUNT(*) FROM digest_deliveries WHERE tenant_id = $1", demoTenant.ID)).IsNil()
	Expect(eventsLeft).Equals(0)
	Expect(deliveriesLeft).Equals(0)
}
