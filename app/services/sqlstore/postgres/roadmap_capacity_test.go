package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/services/sqlstore/postgres"
)

// capTestContext returns a background context carrying a synthetic request,
// which read-model mapping (e.g. avatar URLs) expects even outside HTTP tests.
func capTestContext() context.Context {
	u, _ := url.Parse("http://demo.test.fider.io")
	return context.WithValue(context.Background(), app.RequestCtxKey, web.Request{URL: u})
}

func intPtr(v int) *int { return &v }

// ensureMigrations applies any pending migration (including the roadmap
// capacity migration) so these tests are self-contained against a fresh test DB.
func ensureMigrations(t *testing.T) {
	t.Helper()
	if err := dbx.Migrate(context.Background(), "/migrations"); err != nil {
		t.Fatalf("failed to run migrations: %v", err)
	}
}

// freshPostByID reloads a post the way the HTTP handler does before dispatching
// a status change, so each command carries the current committed state.
func freshPostByID(t *testing.T, ctx context.Context, id int) *entity.Post {
	t.Helper()
	q := &query.GetPostByID{PostID: id}
	if err := bus.Dispatch(ctx, q); err != nil {
		t.Fatalf("failed to load post %d: %v", id, err)
	}
	return q.Result
}

// TestRoadmapCapacity_SequentialFIFOAndPromotion exercises the full lifecycle on
// the shared rolled-back test transaction: cap=2, three posts, the third is
// waitlisted in stable order, moving an occupant out promotes the head exactly
// once, and replaying the same event does not promote again.
func TestRoadmapCapacity_SequentialFIFOAndPromotion(t *testing.T) {
	ensureMigrations(t)
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	setCapacity := &cmd.SetRoadmapStageCapacity{Status: enum.PostPlanned, Capacity: intPtr(2)}
	Expect(bus.Dispatch(jonSnowCtx, setCapacity)).IsNil()
	Expect(setCapacity.Result).IsNotNil()
	Expect(setCapacity.Result.Capacity).Equals(intPtr(2))
	Expect(setCapacity.Result.Occupied).Equals(0)
	Expect(setCapacity.Result.Waiting).Equals(0)

	capacities := &query.GetRoadmapStageCapacities{}
	Expect(bus.Dispatch(jonSnowCtx, capacities)).IsNil()
	var plannedCapacity *entity.RoadmapStageCapacity
	for _, c := range capacities.Result {
		if c.Status == enum.PostPlanned {
			plannedCapacity = c
		}
	}
	Expect(plannedCapacity).IsNotNil()
	Expect(plannedCapacity.Capacity).Equals(intPtr(2))

	createPost := func(title string) *entity.Post {
		c := &cmd.AddNewPost{Title: title, Description: "roadmap capacity test"}
		Expect(bus.Dispatch(jonSnowCtx, c)).IsNil()
		Expect(c.Result).IsNotNil()
		return c.Result
	}
	p1 := createPost("Capacity sequential post 1")
	p2 := createPost("Capacity sequential post 2")
	p3 := createPost("Capacity sequential post 3")

	changeStatus := func(p *entity.Post, status enum.PostStatus) *cmd.SetPostResponse {
		current := freshPostByID(t, jonSnowCtx, p.ID)
		command := &cmd.SetPostResponse{Post: current, Text: "staff update", Status: status}
		Expect(bus.Dispatch(jonSnowCtx, command)).IsNil()
		return command
	}

	r1 := changeStatus(p1, enum.PostPlanned)
	Expect(r1.Admitted).IsTrue()
	Expect(r1.Waitlisted).IsFalse()
	Expect(r1.Promoted).IsFalse()

	r2 := changeStatus(p2, enum.PostPlanned)
	Expect(r2.Admitted).IsTrue()
	Expect(r2.Waitlisted).IsFalse()

	// Capacity 2 is now full: the third feedback enters the waitlist.
	r3 := changeStatus(p3, enum.PostPlanned)
	Expect(r3.Admitted).IsFalse()
	Expect(r3.Waitlisted).IsTrue()
	Expect(r3.WaitlistPosition).Equals(1)
	Expect(r3.Promoted).IsFalse()

	// The waitlisted post keeps its previous (open) status until promoted.
	p3AfterQueue := freshPostByID(t, jonSnowCtx, p3.ID)
	Expect(p3AfterQueue.Status).Equals(enum.PostOpen)

	waitlist := &query.GetRoadmapWaitlist{Status: enum.PostPlanned}
	Expect(bus.Dispatch(jonSnowCtx, waitlist)).IsNil()
	Expect(waitlist.Result).HasLen(1)
	Expect(waitlist.Result[0].PostID).Equals(p3.ID)
	Expect(waitlist.Result[0].Position).Equals(1)
	if waitlist.Result[0].EnqueuedAt.IsZero() {
		t.Fatal("waitlist entry must have an enqueue timestamp")
	}

	// Moving p1 out of the stage frees a slot and auto-promotes the queue head.
	leave := changeStatus(p1, enum.PostOpen)
	Expect(leave.Promoted).IsTrue()
	Expect(leave.PromotedPostID).Equals(p3.ID)

	Expect(freshPostByID(t, jonSnowCtx, p1.ID).Status).Equals(enum.PostOpen)
	Expect(freshPostByID(t, jonSnowCtx, p2.ID).Status).Equals(enum.PostPlanned)
	Expect(freshPostByID(t, jonSnowCtx, p3.ID).Status).Equals(enum.PostPlanned)

	waitlistAfter := &query.GetRoadmapWaitlist{Status: enum.PostPlanned}
	Expect(bus.Dispatch(jonSnowCtx, waitlistAfter)).IsNil()
	Expect(waitlistAfter.Result).HasLen(0)

	capacitiesAfter := &query.GetRoadmapStageCapacities{}
	Expect(bus.Dispatch(jonSnowCtx, capacitiesAfter)).IsNil()
	for _, c := range capacitiesAfter.Result {
		if c.Status == enum.PostPlanned {
			Expect(c.Occupied).Equals(2) // p2 + promoted p3
			Expect(c.Waiting).Equals(0)
		}
	}

	// Replaying the same move-out event (post is already open) must not promote
	// anything and must not create a second queue entry.
	duplicate := changeStatus(p1, enum.PostOpen)
	Expect(duplicate.Promoted).IsFalse()
	Expect(duplicate.Waitlisted).IsFalse()

	waitlistFinal := &query.GetRoadmapWaitlist{Status: enum.PostPlanned}
	Expect(bus.Dispatch(jonSnowCtx, waitlistFinal)).IsNil()
	Expect(waitlistFinal.Result).HasLen(0)

	var totalQueueRows int
	Expect(trx.Scalar(&totalQueueRows, `
		SELECT COUNT(*) FROM post_waitlist
		WHERE tenant_id = $1 AND stage_status = $2
	`, demoTenant.ID, enum.PostPlanned)).IsNil()
	Expect(totalQueueRows).Equals(1)

	var promotedAt sql.NullTime
	Expect(trx.Scalar(&promotedAt, `
		SELECT promoted_at FROM post_waitlist
		WHERE tenant_id = $1 AND post_id = $2 AND stage_status = $3
	`, demoTenant.ID, p3.ID, enum.PostPlanned)).IsNil()
	Expect(promotedAt.Valid).IsTrue()
}

// TestRoadmapWaitlist_StableTimeOrdering verifies the queue is sorted by
// enqueued_at with the row id as a stable tie-breaker, regardless of insertion
// order.
func TestRoadmapWaitlist_StableTimeOrdering(t *testing.T) {
	ensureMigrations(t)
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	createPost := func(title string) *entity.Post {
		c := &cmd.AddNewPost{Title: title, Description: "ordering test"}
		Expect(bus.Dispatch(jonSnowCtx, c)).IsNil()
		return c.Result
	}
	pa := createPost("Ordering A")
	pb := createPost("Ordering B")
	pc := createPost("Ordering C")
	pd := createPost("Ordering D")
	pe := createPost("Ordering E")

	// Insert in id order A(03:00), B(01:00), C(02:00), D/E(04:00 identical).
	_, err := trx.Execute(`
		INSERT INTO post_waitlist (tenant_id, post_id, stage_status, enqueued_at) VALUES
		 ($1, $2, $3, '2026-12-01T03:00:00Z'),
		 ($1, $4, $3, '2026-12-01T01:00:00Z'),
		 ($1, $5, $3, '2026-12-01T02:00:00Z'),
		 ($1, $6, $3, '2026-12-01T04:00:00Z'),
		 ($1, $7, $3, '2026-12-01T04:00:00Z')
	`, demoTenant.ID, pa.ID, enum.PostPlanned, pb.ID, pc.ID, pd.ID, pe.ID)
	Expect(err).IsNil()

	wl := &query.GetRoadmapWaitlist{Status: enum.PostPlanned}
	Expect(bus.Dispatch(jonSnowCtx, wl)).IsNil()
	Expect(wl.Result).HasLen(5)

	expectedOrder := []int{pb.ID, pc.ID, pa.ID, pd.ID, pe.ID}
	for i, expectedPostID := range expectedOrder {
		Expect(wl.Result[i].PostID).Equals(expectedPostID)
		Expect(wl.Result[i].Position).Equals(i + 1)
	}
}

// TestRoadmapCapacity_PromotionOnMarkDuplicate covers the alternate status-exit
// path: marking a planned post as duplicate leaves the capped stage and must
// promote the waitlist head through the same idempotent machinery.
func TestRoadmapCapacity_PromotionOnMarkDuplicate(t *testing.T) {
	ensureMigrations(t)
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	Expect(bus.Dispatch(jonSnowCtx, &cmd.SetRoadmapStageCapacity{
		Status:   enum.PostPlanned,
		Capacity: intPtr(1),
	})).IsNil()

	createPost := func(title string) *entity.Post {
		c := &cmd.AddNewPost{Title: title, Description: "duplicate exit test"}
		Expect(bus.Dispatch(jonSnowCtx, c)).IsNil()
		return c.Result
	}
	occupant := createPost("Duplicate-path occupant")
	original := createPost("Duplicate target original")
	queued := createPost("Duplicate-path queued")

	toPlanned := func(p *entity.Post) *cmd.SetPostResponse {
		current := freshPostByID(t, jonSnowCtx, p.ID)
		command := &cmd.SetPostResponse{Post: current, Text: "planned", Status: enum.PostPlanned}
		Expect(bus.Dispatch(jonSnowCtx, command)).IsNil()
		return command
	}
	Expect(toPlanned(occupant).Admitted).IsTrue()
	queuedCommand := toPlanned(queued)
	Expect(queuedCommand.Waitlisted).IsTrue()
	Expect(queuedCommand.WaitlistPosition).Equals(1)

	occupantFresh := freshPostByID(t, jonSnowCtx, occupant.ID)
	originalFresh := freshPostByID(t, jonSnowCtx, original.ID)
	duplicate := &cmd.MarkPostAsDuplicate{Post: occupantFresh, Original: originalFresh}
	Expect(bus.Dispatch(jonSnowCtx, duplicate)).IsNil()

	Expect(freshPostByID(t, jonSnowCtx, occupant.ID).Status).Equals(enum.PostDuplicate)
	Expect(freshPostByID(t, jonSnowCtx, queued.ID).Status).Equals(enum.PostPlanned)

	waitlist := &query.GetRoadmapWaitlist{Status: enum.PostPlanned}
	Expect(bus.Dispatch(jonSnowCtx, waitlist)).IsNil()
	Expect(waitlist.Result).HasLen(0)

	capacities := &query.GetRoadmapStageCapacities{}
	Expect(bus.Dispatch(jonSnowCtx, capacities)).IsNil()
	for _, c := range capacities.Result {
		if c.Status == enum.PostPlanned {
			Expect(c.Occupied).Equals(1) // promoted queued post fills the single slot
			Expect(c.Waiting).Equals(0)
		}
	}
}

// capScenario is the isolated fixture for the concurrency verification.
type capScenario struct {
	tenant *entity.Tenant
	mod1   *entity.User
	mod2   *entity.User
	posts  []*entity.Post
	db     *sql.DB
}

// newCapScenario creates a dedicated tenant, two collaborator moderators and
// three feedback posts, and configures the planned stage with capacity 2.
// All data is committed on independent connections so concurrent transactions
// observe it exactly like real HTTP requests.
func newCapScenario(t *testing.T, iteration int) *capScenario {
	t.Helper()
	// Ensure the real PostgreSQL handlers are registered (the package's
	// TestMain seeds the database; SetupDatabaseTest is not used here because
	// this scenario drives independent committed transactions).
	bus.Init(postgres.Service{})

	db := dbx.Connection()
	suffix := fmt.Sprintf("%d-%d", time.Now().UnixNano(), iteration)
	subdomain := "uid71cap" + suffix

	var tenantID int
	err := db.QueryRow(`
		INSERT INTO tenants (name, subdomain, created_at, status, is_private, custom_css, logo_bkey,
		                     locale, is_email_auth_allowed, is_feed_enabled, prevent_indexing,
		                     is_moderation_enabled, is_pro)
		VALUES ($1, $2, NOW(), 1, false, '', '', 'en', true, true, false, false, false)
		RETURNING id
	`, "UID71 Capacity "+suffix, subdomain).Scan(&tenantID)
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	createModerator := func(label string) *entity.User {
		var userID int
		err := db.QueryRow(`
			INSERT INTO users (name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey)
			VALUES ($1, $2, $3, NOW(), 2, 1, 2, '')
			RETURNING id
		`, label, fmt.Sprintf("%s-%s@cap.test", label, suffix), tenantID).Scan(&userID)
		if err != nil {
			t.Fatalf("create moderator %s: %v", label, err)
		}
		return &entity.User{ID: userID, Tenant: &entity.Tenant{ID: tenantID}, Name: label,
			Role: enum.RoleCollaborator, Status: enum.UserActive}
	}
	mod1 := createModerator("Moderator One")
	mod2 := createModerator("Moderator Two")

	if _, err := db.Exec(`
		INSERT INTO roadmap_stage_capacities (tenant_id, status, capacity, created_at, updated_at)
		VALUES ($1, $2, 2, NOW(), NOW())
	`, tenantID, enum.PostPlanned); err != nil {
		t.Fatalf("set capacity: %v", err)
	}

	s := &capScenario{
		tenant: &entity.Tenant{ID: tenantID, Name: "UID71 Capacity " + suffix, Subdomain: subdomain, Locale: "en"},
		mod1:   mod1,
		mod2:   mod2,
		db:     db,
	}

	// Three feedback posts, created one after another through the real command
	// path in their own committed transactions.
	for i := 0; i < 3; i++ {
		c := &cmd.AddNewPost{
			Title:       fmt.Sprintf("UID71 quarter-plan feedback #%d (%s)", i+1, suffix),
			Description: "Concurrent roadmap capacity verification",
		}
		if err := s.dispatch(mod1, c); err != nil {
			t.Fatalf("create post %d: %v", i+1, err)
		}
		if c.Result == nil {
			t.Fatalf("create post %d returned no result", i+1)
		}
		s.posts = append(s.posts, c.Result)
	}
	return s
}

// dispatch runs a bus command in a brand-new committed transaction whose
// context carries the scenario tenant and the acting moderator — the same
// wiring the HTTP middleware provides per request.
func (s *capScenario) dispatch(user *entity.User, msgs ...bus.Msg) error {
	trx, err := dbx.BeginTx(context.Background())
	if err != nil {
		return err
	}
	ctx := context.WithValue(capTestContext(), app.TransactionCtxKey, trx)
	ctx = context.WithValue(ctx, app.TenantCtxKey, s.tenant)
	if user != nil {
		ctx = context.WithValue(ctx, app.UserCtxKey, user)
	}
	if err := bus.Dispatch(ctx, msgs...); err != nil {
		_ = trx.Rollback()
		return err
	}
	return trx.Commit()
}

func (s *capScenario) moderatorFor(goroutine int) *entity.User {
	if goroutine%2 == 0 {
		return s.mod1
	}
	return s.mod2
}

func (s *capScenario) plannedPostIDs(t *testing.T) []int {
	t.Helper()
	rows, err := s.db.Query(`SELECT id FROM posts WHERE tenant_id = $1 AND status = $2 ORDER BY id`,
		s.tenant.ID, enum.PostPlanned)
	if err != nil {
		t.Fatalf("query planned posts: %v", err)
	}
	defer rows.Close()
	ids := make([]int, 0)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan planned id: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

func (s *capScenario) activeWaitlistPostIDs(t *testing.T) []int {
	t.Helper()
	rows, err := s.db.Query(`SELECT post_id FROM post_waitlist
		WHERE tenant_id = $1 AND stage_status = $2 AND promoted_at IS NULL ORDER BY enqueued_at, id`,
		s.tenant.ID, enum.PostPlanned)
	if err != nil {
		t.Fatalf("query waitlist: %v", err)
	}
	defer rows.Close()
	ids := make([]int, 0)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan waitlist id: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

func (s *capScenario) postStatus(t *testing.T, postID int) enum.PostStatus {
	t.Helper()
	var status enum.PostStatus
	if err := s.db.QueryRow(`SELECT status FROM posts WHERE tenant_id = $1 AND id = $2`,
		s.tenant.ID, postID).Scan(&status); err != nil {
		t.Fatalf("query post status %d: %v", postID, err)
	}
	return status
}

func (s *capScenario) waitlistRowCount(t *testing.T) (total int, promoted int) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM post_waitlist WHERE tenant_id = $1 AND stage_status = $2`,
		s.tenant.ID, enum.PostPlanned).Scan(&total); err != nil {
		t.Fatalf("count waitlist rows: %v", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM post_waitlist WHERE tenant_id = $1 AND stage_status = $2 AND promoted_at IS NOT NULL`,
		s.tenant.ID, enum.PostPlanned).Scan(&promoted); err != nil {
		t.Fatalf("count promoted rows: %v", err)
	}
	return total, promoted
}

// TestRoadmapCapacity_ConcurrentModerators is the acceptance scenario from the
// task: capacity 2, three feedback posts and two moderators changing statuses
// concurrently. It verifies the roster (exactly one waitlisted, time-stable)
// and the final stages, then races duplicate move-out events to prove a slot
// free promotes the queue head exactly once. The loop repeats the race many
// times and is also run under `go test -race -count=N`.
func TestRoadmapCapacity_ConcurrentModerators(t *testing.T) {
	ensureMigrations(t)

	for iteration := 0; iteration < 5; iteration++ {
		scenario := newCapScenario(t, iteration)

		// ---- Phase 1: three concurrent "move to planned" requests from the
		// two moderators, released through a barrier to maximize overlap. ----
		barrier := make(chan struct{})
		var wg sync.WaitGroup
		commands := make([]*cmd.SetPostResponse, 3)
		errs := make([]error, 3)
		for i := 0; i < 3; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-barrier
				// Each request carries its own fresh post entity (status open).
				postCopy := &entity.Post{ID: scenario.posts[i].ID, Number: scenario.posts[i].Number, Status: enum.PostOpen}
				command := &cmd.SetPostResponse{
					Post:   postCopy,
					Text:   fmt.Sprintf("moderator %d requests planned for feedback #%d", i%2+1, i+1),
					Status: enum.PostPlanned,
				}
				errs[i] = scenario.dispatch(scenario.moderatorFor(i), command)
				commands[i] = command
			}(i)
		}
		close(barrier)
		wg.Wait()

		for i, err := range errs {
			if err != nil {
				t.Fatalf("iteration %d: concurrent entry %d failed: %v", iteration, i, err)
			}
		}

		planned := scenario.plannedPostIDs(t)
		queued := scenario.activeWaitlistPostIDs(t)
		if len(planned) != 2 {
			t.Fatalf("iteration %d: expected exactly 2 posts in planned, got %d (%v)", iteration, len(planned), planned)
		}
		if len(queued) != 1 {
			t.Fatalf("iteration %d: expected exactly 1 waitlisted post, got %d (%v)", iteration, len(queued), queued)
		}
		queuedID := queued[0]
		if scenario.postStatus(t, queuedID) != enum.PostOpen {
			t.Fatalf("iteration %d: waitlisted post %d must stay open until promoted", iteration, queuedID)
		}
		for _, id := range planned {
			if scenario.postStatus(t, id) != enum.PostPlanned {
				t.Fatalf("iteration %d: occupant %d must be planned", iteration, id)
			}
		}

		// The command outcomes must agree with the persisted roster.
		waitlistedCommands := 0
		admittedCommands := 0
		for _, command := range commands {
			if command.Waitlisted {
				waitlistedCommands++
				if command.WaitlistPosition != 1 {
					t.Fatalf("iteration %d: waitlist position must be 1, got %d", iteration, command.WaitlistPosition)
				}
				if command.Post.ID != queuedID {
					t.Fatalf("iteration %d: command queued post %d but roster has %d", iteration, command.Post.ID, queuedID)
				}
			}
			if command.Admitted {
				admittedCommands++
			}
		}
		if waitlistedCommands != 1 || admittedCommands != 2 {
			t.Fatalf("iteration %d: expected 1 waitlisted + 2 admitted command outcomes, got %d waitlisted / %d admitted",
				iteration, waitlistedCommands, admittedCommands)
		}

		// ---- Phase 2: the two moderators simultaneously emit the SAME
		// move-out event for one occupant (duplicate status events racing).
		// Exactly one vacancy is created; the queue head is promoted once. ----
		occupantID := planned[0]
		barrier2 := make(chan struct{})
		var wg2 sync.WaitGroup
		moveErrs := make([]error, 2)
		promotedBy := make([]bool, 2)
		promotedPostBy := make([]int, 2)
		for g := 0; g < 2; g++ {
			wg2.Add(1)
			go func(g int) {
				defer wg2.Done()
				<-barrier2
				// Both requests read the occupant as planned before either commits.
				stalePost := &entity.Post{ID: occupantID, Number: 0, Status: enum.PostPlanned}
				command := &cmd.SetPostResponse{
					Post:   stalePost,
					Text:   "move the post out of the quarter-plan stage",
					Status: enum.PostOpen,
				}
				moveErrs[g] = scenario.dispatch(scenario.moderatorFor(g), command)
				promotedBy[g] = command.Promoted
				promotedPostBy[g] = command.PromotedPostID
			}(g)
		}
		close(barrier2)
		wg2.Wait()

		for g, err := range moveErrs {
			if err != nil {
				t.Fatalf("iteration %d: duplicate move-out %d failed: %v", iteration, g, err)
			}
		}

		promotions := 0
		for g := 0; g < 2; g++ {
			if promotedBy[g] {
				promotions++
				if promotedPostBy[g] != queuedID {
					t.Fatalf("iteration %d: promotion %d targeted post %d, expected queue head %d",
						iteration, g, promotedPostBy[g], queuedID)
				}
			}
		}
		if promotions != 1 {
			t.Fatalf("iteration %d: duplicate move-out race must promote exactly once, got %d promotions (%v/%v)",
				iteration, promotions, promotedBy[0], promotedBy[1])
		}

		// ---- Final roster and stage reconciliation. ----
		finalPlanned := scenario.plannedPostIDs(t)
		finalQueue := scenario.activeWaitlistPostIDs(t)
		if len(finalPlanned) != 2 {
			t.Fatalf("iteration %d: final planned count must be 2, got %v", iteration, finalPlanned)
		}
		if len(finalQueue) != 0 {
			t.Fatalf("iteration %d: waitlist must be empty after promotion, got %v", iteration, finalQueue)
		}
		if scenario.postStatus(t, occupantID) != enum.PostOpen {
			t.Fatalf("iteration %d: moved-out occupant %d must be open", iteration, occupantID)
		}
		if scenario.postStatus(t, queuedID) != enum.PostPlanned {
			t.Fatalf("iteration %d: promoted queue head %d must now be planned", iteration, queuedID)
		}
		// The other original occupant stays in the stage.
		otherOccupant := planned[1]
		if scenario.postStatus(t, otherOccupant) != enum.PostPlanned {
			t.Fatalf("iteration %d: other occupant %d must remain planned", iteration, otherOccupant)
		}
		totalRows, promotedRows := scenario.waitlistRowCount(t)
		if totalRows != 1 || promotedRows != 1 {
			t.Fatalf("iteration %d: expected exactly 1 waitlist row, promoted once; got total=%d promoted=%d",
				iteration, totalRows, promotedRows)
		}

		// ---- Phase 3: a later replay of the move-out (state already open) is
		// a no-op for capacity and must not promote anything else. ----
		reloaded := scenario.loadPost(t, occupantID)
		replay := &cmd.SetPostResponse{
			Post:   reloaded,
			Text:   "replayed duplicate status event",
			Status: enum.PostOpen,
		}
		if err := scenario.dispatch(scenario.mod1, replay); err != nil {
			t.Fatalf("iteration %d: replayed move-out failed: %v", iteration, err)
		}
		if replay.Promoted {
			t.Fatalf("iteration %d: replayed event must not promote", iteration)
		}
		if len(scenario.plannedPostIDs(t)) != 2 || len(scenario.activeWaitlistPostIDs(t)) != 0 {
			t.Fatalf("iteration %d: state changed after replay", iteration)
		}
	}
}

// loadPost reloads a post through the real query path in its own committed
// transaction, mirroring the handler's pre-dispatch read.
func (s *capScenario) loadPost(t *testing.T, postID int) *entity.Post {
	t.Helper()
	trx, err := dbx.BeginTx(context.Background())
	if err != nil {
		t.Fatalf("begin load tx: %v", err)
	}
	ctx := context.WithValue(capTestContext(), app.TransactionCtxKey, trx)
	ctx = context.WithValue(ctx, app.TenantCtxKey, s.tenant)
	q := &query.GetPostByID{PostID: postID}
	if err := bus.Dispatch(ctx, q); err != nil {
		_ = trx.Rollback()
		t.Fatalf("load post %d: %v", postID, err)
	}
	if err := trx.Commit(); err != nil {
		t.Fatalf("commit load tx: %v", err)
	}
	return q.Result
}
