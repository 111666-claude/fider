package postgres_test

import (
	"context"
	"fmt"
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
)

// raceBaseCtx carries the synthetic request value that Post.ToModel needs when
// building avatar asset URLs; the per-transaction contexts derive from it.
var raceBaseCtx = func() context.Context {
	u, _ := url.Parse("http://cdn.test.fider.io")
	return context.WithValue(context.Background(), app.RequestCtxKey, web.Request{URL: u})
}()

// raceCtx builds a context owning an independent transaction plus the demo
// tenant and Jon Snow user, mirroring a real HTTP request scope.
func raceCtx(trx *dbx.Trx) context.Context {
	ctx := context.WithValue(raceBaseCtx, app.TransactionCtxKey, trx)
	ctx = context.WithValue(ctx, app.TenantCtxKey, demoTenant)
	ctx = context.WithValue(ctx, app.UserCtxKey, jonSnow)
	return ctx
}

func versionPtr(v int) *int { return &v }

// versionConflictFrom unwraps the bus error and asserts it is the typed
// optimistic-concurrency conflict carrying the current post.
func versionConflictFrom(t *testing.T, err error) *entity.VersionConflictError {
	t.Helper()
	if err == nil {
		t.Fatal("expected a version conflict error, got nil")
	}
	vc, ok := errors.Cause(err).(*entity.VersionConflictError)
	if !ok {
		t.Fatalf("expected *entity.VersionConflictError, got %T: %v", errors.Cause(err), err)
	}
	return vc
}

// getPostByNumber is a small helper for the scenario tests.
func getPostByNumber(t *testing.T, ctx context.Context, number int) *entity.Post {
	t.Helper()
	q := &query.GetPostByNumber{Number: number}
	if err := bus.Dispatch(ctx, q); err != nil {
		t.Fatalf("GetPostByNumber(%d) failed: %v", number, err)
	}
	if q.Result == nil {
		t.Fatalf("GetPostByNumber(%d) returned nil post", number)
	}
	return q.Result
}

// TestPostVersion_ReadReturnsRevisionAndLegacyWriteBumps verifies that every
// read exposes the revision (starting at 1) and that clients which omit the
// condition keep the original unconditional behavior while the revision still
// advances for conditional clients.
func TestPostVersion_ReadReturnsRevisionAndLegacyWriteBumps(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	created := &cmd.AddNewPost{Title: "Revision baseline post title", Description: "initial"}
	Expect(bus.Dispatch(jonSnowCtx, created)).IsNil()
	Expect(created.Result.Version).Equals(1)

	read := getPostByNumber(t, jonSnowCtx, created.Result.Number)
	Expect(read.Version).Equals(1)

	// Old client: no version condition -> unconditional update, legacy behavior.
	legacy := &cmd.UpdatePost{Post: read, Title: "Revision baseline post title edited", Description: "legacy save"}
	Expect(bus.Dispatch(jonSnowCtx, legacy)).IsNil()
	Expect(legacy.Result).IsNotNil()
	Expect(legacy.Result.Version).Equals(2)

	readAgain := getPostByNumber(t, jonSnowCtx, created.Result.Number)
	Expect(readAgain.Version).Equals(2)
	Expect(readAgain.Title).Equals("Revision baseline post title edited")
}

// TestPostVersion_TwoEditorsAndConcurrentStatus is the end-to-end concurrency
// check from the task: two editors hold the same revision; the first save wins,
// the stale second save gets a conflict with the current revision/content and
// cannot overwrite; a concurrent status change is guarded too; after refreshing
// and retrying, Bob's wording and the moderator's status coexist in the final
// row.
func TestPostVersion_TwoEditorsAndConcurrentStatus(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Arya plays the second editor; promote her to collaborator for the scenario.
	aryaStark.Role = enum.RoleCollaborator
	_, err := trx.Execute("UPDATE users SET role = $1 WHERE id = $2", int(enum.RoleCollaborator), aryaStark.ID)
	Expect(err).IsNil()

	created := &cmd.AddNewPost{Title: "Dark mode for the admin panel", Description: "We would like a dark theme."}
	Expect(bus.Dispatch(jonSnowCtx, created)).IsNil()
	number := created.Result.Number
	Expect(created.Result.Version).Equals(1)

	// Both editors open the same feedback and read revision 1.
	editorA := getPostByNumber(t, jonSnowCtx, number)
	editorB := getPostByNumber(t, aryaStarkCtx, number)
	Expect(editorA.Version).Equals(1)
	Expect(editorB.Version).Equals(1)

	// Editor A (Jon) saves title + description against revision 1 -> wins, rev 2.
	aSave := &cmd.UpdatePost{
		Post:            editorA,
		Title:           "Dark mode for the admin panel (Alice)",
		Description:     "Alice refined the description after discussing with the team.",
		ExpectedVersion: versionPtr(1),
	}
	Expect(bus.Dispatch(jonSnowCtx, aSave)).IsNil()
	Expect(aSave.Result.Version).Equals(2)
	Expect(aSave.Result.Title).Equals("Dark mode for the admin panel (Alice)")

	// Editor B (Arya) still holds revision 1 and saves her own wording -> conflict.
	bSave := &cmd.UpdatePost{
		Post:            editorB,
		Title:           "Please add a dark theme",
		Description:     "Bob wrote his own description.",
		ExpectedVersion: versionPtr(1),
	}
	err = bus.Dispatch(aryaStarkCtx, bSave)
	vc := versionConflictFrom(t, err)
	Expect(vc.ExpectedVersion).Equals(1)
	Expect(vc.CurrentVersion).Equals(2)
	Expect(vc.Current.Version).Equals(2)
	Expect(vc.Current.Title).Equals(aSave.Title)
	Expect(vc.Current.Description).Equals(aSave.Description)
	// The conflict payload carries the full current post so the client can retry.
	Expect(vc.Current.Number).Equals(number)
	Expect(vc.Current.Status).Equals(enum.PostOpen)

	// The stale save did not overwrite Editor A's change.
	afterStaleEdit := getPostByNumber(t, jonSnowCtx, number)
	Expect(afterStaleEdit.Version).Equals(2)
	Expect(afterStaleEdit.Title).Equals(aSave.Title)
	Expect(afterStaleEdit.Description).Equals(aSave.Description)

	// A concurrent status modification by the moderator also read revision 1.
	// Marking it Planned with the stale revision must conflict (status cannot
	// bypass the version condition).
	staleStatus := &cmd.SetPostResponse{
		Post:            getPostByNumber(t, jonSnowCtx, number),
		Text:            "Planned for the next release.",
		Status:          enum.PostPlanned,
		ExpectedVersion: versionPtr(1),
	}
	err = bus.Dispatch(jonSnowCtx, staleStatus)
	vc = versionConflictFrom(t, err)
	Expect(vc.CurrentVersion).Equals(2)
	Expect(vc.Current.Status).Equals(enum.PostOpen)

	afterStaleStatus := getPostByNumber(t, jonSnowCtx, number)
	Expect(afterStaleStatus.Status).Equals(enum.PostOpen)
	Expect(afterStaleStatus.Version).Equals(2)
	Expect(afterStaleStatus.Response).IsNil()

	// The moderator retries the status change against the current revision 2 ->
	// success, revision 3, status Planned with the response text.
	statusRetry := &cmd.SetPostResponse{
		Post:            afterStaleStatus,
		Text:            "Planned for the next release.",
		Status:          enum.PostPlanned,
		ExpectedVersion: versionPtr(2),
	}
	Expect(bus.Dispatch(jonSnowCtx, statusRetry)).IsNil()

	// Editor B refreshes and now sees Alice's wording plus the Planned status at rev 3.
	bRefresh := getPostByNumber(t, aryaStarkCtx, number)
	Expect(bRefresh.Version).Equals(3)
	Expect(bRefresh.Status).Equals(enum.PostPlanned)
	Expect(bRefresh.Title).Equals(aSave.Title)
	Expect(bRefresh.Response).IsNotNil()
	Expect(bRefresh.Response.Text).Equals("Planned for the next release.")

	// Editor B deliberately retries her edit on the fresh revision 3 -> wins, rev 4.
	bRetry := &cmd.UpdatePost{
		Post:            bRefresh,
		Title:           "Please add a dark theme (Bob final)",
		Description:     "Bob merged his wording on top of Alice's revision.",
		ExpectedVersion: versionPtr(3),
	}
	Expect(bus.Dispatch(aryaStarkCtx, bRetry)).IsNil()
	Expect(bRetry.Result.Version).Equals(4)

	// Final cross-check of the persisted aggregate: Bob's title/description and
	// the moderator's Planned status/response coexist, with exactly one revision
	// per successful mutation (create=1, Alice edit=2, status=3, Bob retry=4).
	final := getPostByNumber(t, jonSnowCtx, number)
	Expect(final.Version).Equals(4)
	Expect(final.Title).Equals("Please add a dark theme (Bob final)")
	Expect(final.Description).Equals("Bob merged his wording on top of Alice's revision.")
	Expect(final.Status).Equals(enum.PostPlanned)
	Expect(final.Response).IsNotNil()
	Expect(final.Response.Text).Equals("Planned for the next release.")
	Expect(final.Response.User.ID).Equals(jonSnow.ID)
}

// TestPostVersion_TagChangesAreGuarded verifies tag assignment/removal participate
// in the same revision condition and that clients omitting the version keep the
// legacy behavior.
func TestPostVersion_TagChangesAreGuarded(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	tagDesign := &cmd.AddNewTag{Name: "Design", Color: "123456", IsPublic: true}
	Expect(bus.Dispatch(jonSnowCtx, tagDesign)).IsNil()
	tagPerformance := &cmd.AddNewTag{Name: "Performance", Color: "654321", IsPublic: true}
	Expect(bus.Dispatch(jonSnowCtx, tagPerformance)).IsNil()
	tagMobile := &cmd.AddNewTag{Name: "Mobile", Color: "ABCDEF", IsPublic: true}
	Expect(bus.Dispatch(jonSnowCtx, tagMobile)).IsNil()

	created := &cmd.AddNewPost{Title: "Tag versioning post title", Description: "tag scenario"}
	Expect(bus.Dispatch(jonSnowCtx, created)).IsNil()
	number := created.Result.Number

	readPost := func() *entity.Post { return getPostByNumber(t, jonSnowCtx, number) }

	// Legacy client (no version) assigning a tag still works and advances rev 1 -> 2.
	legacyAssign := &cmd.AssignTag{Tag: tagDesign.Result, Post: readPost()}
	Expect(bus.Dispatch(jonSnowCtx, legacyAssign)).IsNil()
	Expect(legacyAssign.Result).IsNotNil()
	Expect(legacyAssign.Result.Version).Equals(2)

	// Versioned assignment of a second tag against rev 2 -> rev 3.
	assignPerformance := &cmd.AssignTag{
		Tag:             tagPerformance.Result,
		Post:            readPost(),
		ExpectedVersion: versionPtr(2),
	}
	Expect(bus.Dispatch(jonSnowCtx, assignPerformance)).IsNil()
	Expect(assignPerformance.Result.Version).Equals(3)
	Expect(assignPerformance.Result.Tags).HasLen(2)

	// Stale versioned assignment of a not-yet-assigned tag -> conflict at rev 3;
	// the tag must not be inserted.
	staleAssign := &cmd.AssignTag{
		Tag:             tagMobile.Result,
		Post:            readPost(),
		ExpectedVersion: versionPtr(1),
	}
	err := bus.Dispatch(jonSnowCtx, staleAssign)
	vc := versionConflictFrom(t, err)
	Expect(vc.ExpectedVersion).Equals(1)
	Expect(vc.CurrentVersion).Equals(3)

	// Stale unassign of an assigned tag -> conflict as well.
	staleUnassign := &cmd.UnassignTag{
		Tag:             tagDesign.Result,
		Post:            readPost(),
		ExpectedVersion: versionPtr(2),
	}
	err = bus.Dispatch(jonSnowCtx, staleUnassign)
	vc = versionConflictFrom(t, err)
	Expect(vc.CurrentVersion).Equals(3)

	// Correct-version removal of the Design tag against rev 3 -> rev 4.
	unassignDesign := &cmd.UnassignTag{
		Tag:             tagDesign.Result,
		Post:            readPost(),
		ExpectedVersion: versionPtr(3),
	}
	Expect(bus.Dispatch(jonSnowCtx, unassignDesign)).IsNil()
	Expect(unassignDesign.Result.Version).Equals(4)

	final := readPost()
	Expect(final.Version).Equals(4)
	Expect(final.Tags).HasLen(1)
	Expect(final.Tags[0]).Equals(tagPerformance.Result.Slug)
}

// TestPostVersion_ParallelConditionalWritesOneWinner fires N simultaneous
// conditional updates all carrying the same stale revision through independent
// transactions (like concurrent HTTP requests). The atomic SQL predicate must
// let exactly one succeed; every other gets a conflict and the revision advances
// exactly once.
func TestPostVersion_ParallelConditionalWritesOneWinner(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Create and commit a dedicated post so each goroutine can own a transaction.
	createTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	createCtx := raceCtx(createTrx)

	created := &cmd.AddNewPost{Title: "Parallel race post title", Description: "race"}
	Expect(bus.Dispatch(createCtx, created)).IsNil()
	Expect(createTrx.Commit()).IsNil()
	postID := created.Result.ID
	number := created.Result.Number
	defer cleanupVersionRacePost(t, postID)

	const writers = 8
	var wg sync.WaitGroup
	results := make(chan error, writers)

	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()

			trx, err := dbx.BeginTx(context.Background())
			if err != nil {
				results <- err
				return
			}
			ctx := raceCtx(trx)

			expected := 1
			update := &cmd.UpdatePost{
				Post:            &entity.Post{ID: postID, Number: number},
				Title:           fmt.Sprintf("Parallel race winner %d", i),
				Description:     "concurrent conditional write",
				ExpectedVersion: &expected,
			}

			if err := bus.Dispatch(ctx, update); err != nil {
				_ = trx.Rollback()
				results <- err
				return
			}
			if err := trx.Commit(); err != nil {
				results <- err
				return
			}
			results <- nil
		}(i)
	}

	wg.Wait()
	close(results)

	successes, conflicts, unexpected := 0, 0, 0
	conflictCurrentVersion := 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case func() bool { _, ok := errors.Cause(err).(*entity.VersionConflictError); return ok }():
			conflicts++
			vc := errors.Cause(err).(*entity.VersionConflictError)
			conflictCurrentVersion = vc.CurrentVersion
		default:
			unexpected++
			t.Errorf("unexpected parallel write error: %v", err)
		}
	}

	Expect(successes).Equals(1)
	Expect(conflicts).Equals(writers - 1)
	Expect(unexpected).Equals(0)
	Expect(conflictCurrentVersion).Equals(2)

	// Final persisted revision is exactly 2 (one successful bump from 1).
	readTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	readCtx := raceCtx(readTrx)
	final := getPostByNumber(t, readCtx, number)
	_ = readTrx.Rollback()
	Expect(final.Version).Equals(2)
}

// cleanupVersionRacePost removes the committed race post and its children so
// the shared test database stays isolated from later tests in the package.
func cleanupVersionRacePost(t *testing.T, postID int) {
	t.Helper()
	conn := dbx.Connection()
	stmts := []string{
		"DELETE FROM post_subscribers WHERE post_id = $1",
		"DELETE FROM post_votes WHERE post_id = $1",
		"DELETE FROM post_tags WHERE post_id = $1",
		"DELETE FROM comments WHERE post_id = $1",
		"DELETE FROM attachments WHERE post_id = $1",
		"DELETE FROM notifications WHERE post_id = $1",
		"DELETE FROM mention_notifications WHERE post_id = $1",
		"DELETE FROM posts WHERE id = $1",
	}
	for _, stmt := range stmts {
		if _, err := conn.Exec(stmt, postID); err != nil {
			t.Logf("cleanup statement failed (%s): %v", stmt, err)
		}
	}
}
