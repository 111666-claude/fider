package postgres_test

import (
	"context"
	"net/url"
	"sync"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/services/sqlstore/postgres"
)

// votePointsFixture is a committed, isolated tenant with one user and two posts
// used by the point-budget concurrency and release checks.
type votePointsFixture struct {
	tenant    *entity.Tenant
	user      *entity.User
	post1     *entity.Post
	post2     *entity.Post
	tenantID  int
	userID    int
	post1ID   int
	post2ID   int
	subdomain string
}

func setupVotePointsFixture(t *testing.T, budget int, tag string) *votePointsFixture {
	t.Helper()
	RegisterT(t)
	bus.Init(postgres.Service{})

	db := dbx.Connection()
	subdomain := "vpts" + tag
	email := "vpts." + tag + "@example.com"

	var tenantID int
	err := db.QueryRow(`
		INSERT INTO tenants (name, subdomain, created_at, status, is_private, custom_css, logo_bkey,
			locale, is_email_auth_allowed, is_feed_enabled, prevent_indexing, is_moderation_enabled,
			is_signup_disabled, is_pro, vote_points_budget)
		VALUES ($1, $2, now(), 1, false, '', '', 'en', true, true, false, false, false, true, $3)
		RETURNING id`, "Vote Points "+tag, subdomain, budget,
	).Scan(&tenantID)
	if err != nil {
		t.Fatalf("failed to create fixture tenant: %v", err)
	}

	var userID int
	err = db.QueryRow(`
		INSERT INTO users (name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey)
		VALUES ('Vote Points User', $1, $2, now(), 1, 1, 2, '')
		RETURNING id`, email, tenantID,
	).Scan(&userID)
	if err != nil {
		t.Fatalf("failed to create fixture user: %v", err)
	}

	insertPost := func(number int, slug, title string) *entity.Post {
		var postID int
		err := db.QueryRow(`
			INSERT INTO posts (title, slug, number, description, tenant_id, user_id,
				created_at, status, is_approved, language)
			VALUES ($1, $2, $3, 'a post for vote points verification', $4, $5, now(), 0, true, 'en')
			RETURNING id`, title, slug, number, tenantID, userID,
		).Scan(&postID)
		if err != nil {
			t.Fatalf("failed to create fixture post %d: %v", number, err)
		}
		return &entity.Post{ID: postID, Number: number, Title: title, Status: enum.PostOpen}
	}

	post1 := insertPost(1, "vpts-"+tag+"-one", "First feedback")
	post2 := insertPost(2, "vpts-"+tag+"-two", "Second feedback")

	f := &votePointsFixture{
		tenant:    &entity.Tenant{ID: tenantID, Name: "Vote Points " + tag, Subdomain: subdomain, VotePointsBudget: budget},
		user:      &entity.User{ID: userID, Name: "Vote Points User", Email: email, Tenant: &entity.Tenant{ID: tenantID}, Role: enum.RoleVisitor, Status: enum.UserActive},
		post1:     post1,
		post2:     post2,
		tenantID:  tenantID,
		userID:    userID,
		post1ID:   post1.ID,
		post2ID:   post2.ID,
		subdomain: subdomain,
	}

	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM post_votes WHERE tenant_id = $1", tenantID)
		_, _ = db.Exec("DELETE FROM notifications WHERE tenant_id = $1", tenantID)
		_, _ = db.Exec("DELETE FROM posts WHERE tenant_id = $1", tenantID)
		_, _ = db.Exec("DELETE FROM users WHERE tenant_id = $1", tenantID)
		_, _ = db.Exec("DELETE FROM tenants WHERE id = $1", tenantID)
	})

	return f
}

// vpContext builds a request-like context backed by its own committed transaction,
// mirroring the per-request transaction opened by WebSetup in production.
func vpContext(tenant *entity.Tenant, user *entity.User) (context.Context, *dbx.Trx, error) {
	trx, err := dbx.BeginTx(context.Background())
	if err != nil {
		return nil, nil, err
	}
	u, _ := url.Parse("http://vpts.test.fider.io")
	ctx := context.WithValue(context.Background(), app.RequestCtxKey, web.Request{URL: u})
	ctx = context.WithValue(ctx, app.TransactionCtxKey, trx)
	ctx = context.WithValue(ctx, app.TenantCtxKey, tenant)
	if user != nil {
		ctx = context.WithValue(ctx, app.UserCtxKey, user)
	}
	return ctx, trx, nil
}

// vpDispatch runs messages in a fresh committed transaction.
func vpDispatch(t *testing.T, f *votePointsFixture, msgs ...bus.Msg) {
	t.Helper()
	ctx, trx, err := vpContext(f.tenant, f.user)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if err := bus.Dispatch(ctx, msgs...); err != nil {
		_ = trx.Rollback()
		t.Fatalf("bus dispatch failed: %v", err)
	}
	if err := trx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func vpAllocatedTotal(t *testing.T, f *votePointsFixture) int {
	t.Helper()
	var total int
	err := dbx.Connection().QueryRow(
		`SELECT COALESCE(SUM(points), 0) FROM post_votes WHERE tenant_id = $1 AND user_id = $2`,
		f.tenantID, f.userID,
	).Scan(&total)
	if err != nil {
		t.Fatalf("sum allocated points: %v", err)
	}
	return total
}

func vpPostPoints(t *testing.T, f *votePointsFixture, postID int) (int, bool) {
	t.Helper()
	var points int
	err := dbx.Connection().QueryRow(
		`SELECT points FROM post_votes WHERE tenant_id = $1 AND user_id = $2 AND post_id = $3`,
		f.tenantID, f.userID, postID,
	).Scan(&points)
	if err != nil {
		return 0, false
	}
	return points, true
}

// TestVotePoints_ConcurrentBudget is the headline verification: budget 3, two posts
// and two concurrent requests each allocating 2 points. The combined request is 4
// against a budget of 3, so exactly one allocation succeeds; the committed total
// never exceeds the budget, the balance is 1, and the leaderboard ranks the
// 2-point post first.
func TestVotePoints_ConcurrentBudget(t *testing.T) {
	f := setupVotePointsFixture(t, 3, "conc")

	budgetBefore := &query.GetMyVoteBudget{}
	vpDispatch(t, f, budgetBefore)
	Expect(budgetBefore.Result.Budget).Equals(3)
	Expect(budgetBefore.Result.Used).Equals(0)
	Expect(budgetBefore.Result.Remaining).Equals(3)
	Expect(budgetBefore.Result.Allocations).HasLen(0)

	// Fire both allocations at the same time, each targeting a different post.
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	allocate := func(slot int, post *entity.Post) {
		defer wg.Done()
		<-start
		ctx, trx, err := vpContext(f.tenant, f.user)
		if err != nil {
			errs[slot] = err
			return
		}
		errs[slot] = bus.Dispatch(ctx, &cmd.SetVotePoints{Post: post, User: f.user, Points: 2})
		if errs[slot] != nil {
			_ = trx.Rollback()
		} else if err := trx.Commit(); err != nil {
			errs[slot] = err
			_ = trx.Rollback()
		}
	}

	wg.Add(2)
	go allocate(0, f.post1)
	go allocate(1, f.post2)
	close(start)
	wg.Wait()

	successes, budgetRejections := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Cause(err) == app.ErrVotePointsBudgetExceeded:
			budgetRejections++
		default:
			t.Fatalf("expected either success or budget-exceeded, got %v", err)
		}
	}
	Expect(successes).Equals(1)
	Expect(budgetRejections).Equals(1)

	// The hard invariant: committed allocations never exceed the fixed budget.
	Expect(vpAllocatedTotal(t, f)).Equals(2)

	p1Points, p1Exists := vpPostPoints(t, f, f.post1ID)
	p2Points, p2Exists := vpPostPoints(t, f, f.post2ID)
	Expect(p1Exists || p2Exists).IsTrue()
	Expect(p1Points + p2Points).Equals(2)
	if p1Exists {
		Expect(p1Points).Equals(2)
		Expect(p2Exists).IsFalse()
	} else {
		Expect(p2Points).Equals(2)
		Expect(p1Exists).IsFalse()
	}

	// The budget read model reports the matching balance.
	budgetAfter := &query.GetMyVoteBudget{}
	vpDispatch(t, f, budgetAfter)
	Expect(budgetAfter.Result.Budget).Equals(3)
	Expect(budgetAfter.Result.Used).Equals(2)
	Expect(budgetAfter.Result.Remaining).Equals(1)
	Expect(budgetAfter.Result.Allocations).HasLen(1)
	Expect(budgetAfter.Result.Allocations[0].Points).Equals(2)
	winnerNumber := budgetAfter.Result.Allocations[0].PostNumber
	loserNumber := f.post1.Number
	if winnerNumber == f.post1.Number {
		loserNumber = f.post2.Number
	}

	// The "most-wanted" leaderboard is ordered by allocated points in this tenant
	// and puts the winning (2-point) post ahead of the empty (0-point) one.
	search := &query.SearchPosts{View: "most-wanted", Limit: "all"}
	vpDispatch(t, f, search)
	Expect(len(search.Result)).Equals(2)
	positions := map[int]int{}
	for i, p := range search.Result {
		positions[p.Number] = i
		if p.Number == winnerNumber {
			Expect(p.VotesCount).Equals(2)
			Expect(p.HasVoted).IsTrue()
		}
		if p.Number == loserNumber {
			Expect(p.VotesCount).Equals(0)
			Expect(p.HasVoted).IsFalse()
		}
	}
	Expect(positions[winnerNumber] < positions[loserNumber]).IsTrue()

	t.Logf("concurrent budget=3 scenario: outcomes=%v, balance used=2 remaining=1, ranking=%d before %d",
		errs, search.Result[0].Number, search.Result[1].Number)
}

// TestVotePoints_AdjustAndRelease verifies adjusting allocations up and down, the
// ceiling on a later increase, stable tie ordering, vote removal and post deletion
// releasing points.
func TestVotePoints_AdjustAndRelease(t *testing.T) {
	f := setupVotePointsFixture(t, 3, "adjust")

	// Allocate 2 to post1: used 2, remaining 1.
	vpDispatch(t, f, &cmd.SetVotePoints{Post: f.post1, User: f.user, Points: 2})
	Expect(vpAllocatedTotal(t, f)).Equals(2)

	// A second 2-point allocation cannot fit (2 + 2 > 3).
	err := vpDispatchErr(t, f, &cmd.SetVotePoints{Post: f.post2, User: f.user, Points: 2})
	Expect(errors.Cause(err)).Equals(app.ErrVotePointsBudgetExceeded)
	_, p2Exists := vpPostPoints(t, f, f.post2ID)
	Expect(p2Exists).IsFalse()

	// Adjust post1 down to 1: one point is released.
	vpDispatch(t, f, &cmd.SetVotePoints{Post: f.post1, User: f.user, Points: 1})
	Expect(vpAllocatedTotal(t, f)).Equals(1)

	// Now post2 can take 2: total 1 + 2 = 3, budget exhausted.
	vpDispatch(t, f, &cmd.SetVotePoints{Post: f.post2, User: f.user, Points: 2})
	Expect(vpAllocatedTotal(t, f)).Equals(3)

	// Increasing post1 back to 2 would make 2 (post2) + 2 = 4 and is rejected;
	// post1 keeps its previous allocation of 1.
	err = vpDispatchErr(t, f, &cmd.SetVotePoints{Post: f.post1, User: f.user, Points: 2})
	Expect(errors.Cause(err)).Equals(app.ErrVotePointsBudgetExceeded)
	p1Points, _ := vpPostPoints(t, f, f.post1ID)
	Expect(p1Points).Equals(1)

	// Adjust post2 down to 1 as well, leaving both posts tied at 1 point.
	vpDispatch(t, f, &cmd.SetVotePoints{Post: f.post2, User: f.user, Points: 1})
	Expect(vpAllocatedTotal(t, f)).Equals(2)

	// Equal scores must sort stably by id ascending (post1 was created first).
	search := &query.SearchPosts{View: "most-wanted", Limit: "all"}
	vpDispatch(t, f, search)
	Expect(len(search.Result)).Equals(2)
	Expect(search.Result[0].Number).Equals(f.post1.Number)
	Expect(search.Result[1].Number).Equals(f.post2.Number)
	Expect(search.Result[0].VotesCount).Equals(1)
	Expect(search.Result[1].VotesCount).Equals(1)

	// Removing the vote on post1 releases its point.
	vpDispatch(t, f, &cmd.RemoveVote{Post: f.post1, User: f.user})
	Expect(vpAllocatedTotal(t, f)).Equals(1)
	_, p1Exists := vpPostPoints(t, f, f.post1ID)
	Expect(p1Exists).IsFalse()

	budgetAfterRemove := &query.GetMyVoteBudget{}
	vpDispatch(t, f, budgetAfterRemove)
	Expect(budgetAfterRemove.Result.Used).Equals(1)
	Expect(budgetAfterRemove.Result.Remaining).Equals(2)
	Expect(budgetAfterRemove.Result.Allocations).HasLen(1)
	Expect(budgetAfterRemove.Result.Allocations[0].PostNumber).Equals(f.post2.Number)

	// Deleting post2 removes its allocation and releases the remaining point.
	vpDispatch(t, f, &cmd.SetPostResponse{Post: f.post2, Text: "deleted", Status: enum.PostDeleted})
	Expect(vpAllocatedTotal(t, f)).Equals(0)
	_, p2Exists = vpPostPoints(t, f, f.post2ID)
	Expect(p2Exists).IsFalse()

	budgetAfterDelete := &query.GetMyVoteBudget{}
	vpDispatch(t, f, budgetAfterDelete)
	Expect(budgetAfterDelete.Result.Used).Equals(0)
	Expect(budgetAfterDelete.Result.Remaining).Equals(3)
	Expect(budgetAfterDelete.Result.Allocations).HasLen(0)

	// The deleted post is gone from the leaderboard; post1 remains with score 0.
	searchAfterDelete := &query.SearchPosts{View: "most-wanted", Limit: "all"}
	vpDispatch(t, f, searchAfterDelete)
	Expect(len(searchAfterDelete.Result)).Equals(1)
	Expect(searchAfterDelete.Result[0].Number).Equals(f.post1.Number)
}

// TestVotePoints_ZeroRemovesAllocation verifies that setting points to 0 deletes
// the row instead of leaving a zero-valued allocation.
func TestVotePoints_ZeroRemovesAllocation(t *testing.T) {
	f := setupVotePointsFixture(t, 3, "zero")

	vpDispatch(t, f, &cmd.SetVotePoints{Post: f.post1, User: f.user, Points: 2})
	Expect(vpAllocatedTotal(t, f)).Equals(2)

	vpDispatch(t, f, &cmd.SetVotePoints{Post: f.post1, User: f.user, Points: 0})
	Expect(vpAllocatedTotal(t, f)).Equals(0)
	_, exists := vpPostPoints(t, f, f.post1ID)
	Expect(exists).IsFalse()

	budget := &query.GetMyVoteBudget{}
	vpDispatch(t, f, budget)
	Expect(budget.Result.Remaining).Equals(3)
	Expect(budget.Result.Allocations).HasLen(0)
}

// TestVotePoints_LegacyTenantKeepsClassicCounting verifies that a tenant with the
// feature disabled keeps the old one-user-one-vote rows and COUNT semantics.
func TestVotePoints_LegacyTenantKeepsClassicCounting(t *testing.T) {
	f := setupVotePointsFixture(t, 0, "legacy")

	// The same user voting twice is a no-op thanks to the primary key / ON CONFLICT.
	vpDispatch(t, f, &cmd.AddVote{Post: f.post1, User: f.user})
	vpDispatch(t, f, &cmd.AddVote{Post: f.post1, User: f.user})
	Expect(vpRowCount(t, f, f.post1ID)).Equals(1)

	search := &query.SearchPosts{View: "most-wanted", Limit: "all"}
	vpDispatch(t, f, search)
	Expect(len(search.Result)).Equals(2)
	var p1 *entity.Post
	for _, p := range search.Result {
		if p.Number == f.post1.Number {
			p1 = p
		}
	}
	Expect(p1).IsNotNil()
	Expect(p1.VotesCount).Equals(1)
	Expect(p1.HasVoted).IsTrue()

	// A second user adds a second classic vote.
	other := &entity.User{ID: f.userID + 100000, Tenant: f.tenant}
	// Create a real second user so the foreign key and tenant scoping hold.
	var otherID int
	err := dbx.Connection().QueryRow(`
		INSERT INTO users (name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey)
		VALUES ('Second User', $1, $2, now(), 1, 1, 2, '') RETURNING id`,
		"vpts.legacy.second@example.com", f.tenantID,
	).Scan(&otherID)
	if err != nil {
		t.Fatalf("create second user: %v", err)
	}
	other.ID = otherID
	t.Cleanup(func() { _, _ = dbx.Connection().Exec("DELETE FROM users WHERE id = $1", otherID) })

	vpDispatch(t, f, &cmd.AddVote{Post: f.post1, User: other})
	Expect(vpRowCount(t, f, f.post1ID)).Equals(2)

	search2 := &query.SearchPosts{View: "most-wanted", Limit: "all"}
	vpDispatch(t, f, search2)
	for _, p := range search2.Result {
		if p.Number == f.post1.Number {
			Expect(p.VotesCount).Equals(2)
		}
	}

	// Removing the vote deletes the row and restores the classic count.
	vpDispatch(t, f, &cmd.RemoveVote{Post: f.post1, User: f.user})
	Expect(vpRowCount(t, f, f.post1ID)).Equals(1)
}

func vpDispatchErr(t *testing.T, f *votePointsFixture, msg bus.Msg) error {
	t.Helper()
	ctx, trx, err := vpContext(f.tenant, f.user)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	err = bus.Dispatch(ctx, msg)
	if err != nil {
		_ = trx.Rollback()
		return err
	}
	if err := trx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return nil
}

func vpRowCount(t *testing.T, f *votePointsFixture, postID int) int {
	t.Helper()
	var count int
	if err := dbx.Connection().QueryRow(
		`SELECT COUNT(*) FROM post_votes WHERE tenant_id = $1 AND post_id = $2`,
		f.tenantID, postID,
	).Scan(&count); err != nil {
		t.Fatalf("count vote rows: %v", err)
	}
	return count
}
