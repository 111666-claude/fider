package postgres_test

import (
	"context"
	stderrors "errors"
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
	pkgerrors "github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/worker"
	"github.com/getfider/fider/app/tasks"
)

// asClaimError extracts *entity.ModerationClaimError from a bus error.
func asClaimError(t *testing.T, err error) *entity.ModerationClaimError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a ModerationClaimError but got nil")
	}
	var ce *entity.ModerationClaimError
	if stderrors.As(err, &ce) {
		return ce
	}
	if cause, ok := pkgerrors.Cause(err).(*entity.ModerationClaimError); ok {
		return cause
	}
	t.Fatalf("expected *entity.ModerationClaimError, got %T: %v", err, err)
	return nil
}

func countAuditEvents(t *testing.T, tenantID int, itemType string, itemID int, action string) int {
	t.Helper()
	var n int
	err := trx.Get(&n, `
		SELECT COUNT(*) FROM moderation_audit_events
		WHERE tenant_id = $1 AND item_type = $2 AND item_id = $3 AND action = $4`,
		tenantID, itemType, itemID, action)
	Expect(err).IsNil()
	return n
}

func countAllAuditEvents(t *testing.T, tenantID int, itemType string, itemID int) int {
	t.Helper()
	var n int
	err := trx.Get(&n, `
		SELECT COUNT(*) FROM moderation_audit_events
		WHERE tenant_id = $1 AND item_type = $2 AND item_id = $3`,
		tenantID, itemType, itemID)
	Expect(err).IsNil()
	return n
}

func postApproved(t *testing.T, postID int) bool {
	t.Helper()
	var isApproved bool
	if err := trx.Scalar(&isApproved, `SELECT is_approved FROM posts WHERE id = $1`, postID); err != nil {
		t.Fatalf("failed to read post %d: %v", postID, err)
	}
	return isApproved
}

func countNotificationsForPost(t *testing.T, postID int) int {
	t.Helper()
	var n int
	if err := trx.Get(&n, `SELECT COUNT(*) FROM notifications WHERE post_id = $1`, postID); err != nil {
		t.Fatalf("failed to count notifications for post %d: %v", postID, err)
	}
	return n
}

func findModerationItem(t *testing.T, ctx context.Context, itemType string, itemID int) *query.ModerationItem {
	t.Helper()
	q := &query.GetModerationItems{}
	bus.MustDispatch(ctx, q)
	for _, item := range q.Result {
		if item.Type == itemType && item.ID == itemID {
			return item
		}
	}
	return nil
}

// runTaskInTestTx executes a notification task synchronously inside the
// shared test transaction so its DB writes are visible to the assertions.
func runTaskInTestTx(t *testing.T, trxCtx context.Context, task worker.Task, origin context.Context) {
	t.Helper()
	task.OriginContext = origin
	wc := worker.NewContext(trxCtx, "moderation-lease-verify", task)
	if err := task.Job(wc); err != nil {
		t.Fatalf("notification task %q failed: %v", task.Name, err)
	}
}

// TestModerationLease_TwoModeratorsScenario walks the exact acceptance
// scenario: two moderators claim at the same time (one wins, one is rejected),
// the lease times out and is taken over, the stale claimer's submit is rejected,
// the new claimer conditionally approves, and a retry is idempotent. It then
// verifies final state, the audit trail and notification counts, tenant
// isolation and visitor visibility.
func TestModerationLease_TwoModeratorsScenario(t *testing.T) {
	trxCtx := SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Tasks in this binary have no webhook service; stub it so the approved-post
	// notification task can run end-to-end against the real database.
	bus.AddHandler(func(ctx context.Context, c *cmd.TriggerWebhooks) error { return nil })

	// Arya is a second staff moderator (collaborator). Keep a visitor copy of
	// her entity for the visibility assertions.
	_, err := trx.Execute("UPDATE users SET role = $1 WHERE id = $2 AND tenant_id = $3",
		enum.RoleCollaborator, aryaStark.ID, demoTenant.ID)
	Expect(err).IsNil()
	aryaStark.Role = enum.RoleCollaborator
	aryaVisitorUser := *aryaStark
	aryaVisitorUser.Role = enum.RoleVisitor
	aryaVisitorCtx := withUser(trxCtx, &aryaVisitorUser)
	staffOrigin := context.WithValue(aryaStarkCtx, app.LocaleCtxKey, "en")
	authorOrigin := context.WithValue(sansaStarkCtx, app.LocaleCtxKey, "en")

	// Sansa (a visitor) authors a pending post.
	newPost := &cmd.AddNewPost{Title: "Two moderators race", Description: "A pending idea with no mentions"}
	bus.MustDispatch(sansaStarkCtx, newPost)
	postID := newPost.Result.ID
	_, err = trx.Execute("UPDATE posts SET is_approved = false WHERE id = $1", postID)
	Expect(err).IsNil()

	// The "needs approval" notification that the pending post would have sent
	// to the two staff moderators at creation time.
	pendingPostQ := &query.GetPostByID{PostID: postID}
	bus.MustDispatch(jonSnowCtx, pendingPostQ)
	Expect(pendingPostQ.Result.IsApproved).IsFalse()
	runTaskInTestTx(t, trxCtx, tasks.NotifyAboutNewPost(pendingPostQ.Result), authorOrigin)
	Expect(countNotificationsForPost(t, postID)).Equals(2) // Jon + Arya (staff defaults)
	t.Logf("pending post %d produced 2 awaiting-approval notifications for staff", postID)

	// A regular visitor other than the author cannot open the pending post.
	visitorPost := &query.GetPostByID{PostID: postID}
	err = bus.Dispatch(aryaVisitorCtx, visitorPost)
	Expect(err).IsNotNil()
	Expect(pkgerrors.Cause(err)).Equals(app.ErrNotFound)

	// A moderator from another tenant cannot claim this item: tenant scoping
	// makes the item look missing.
	crossTenantClaim := &cmd.ClaimModerationItem{Type: entity.ModerationItemPost, ItemID: postID}
	err = bus.Dispatch(tonyStarkCtx, crossTenantClaim)
	crossErr := asClaimError(t, err)
	Expect(crossErr.Code).Equals(entity.ModerationClaimErrNotFound)
	var crossClaims int
	Expect(trx.Get(&crossClaims,
		"SELECT COUNT(*) FROM moderation_claims WHERE tenant_id = $1 AND item_id = $2",
		avengersTenant.ID, postID)).IsNil()
	Expect(crossClaims).Equals(0)

	// --- Same-moment claim: Jon wins, Arya is rejected with the holder info. ---
	claimJon := &cmd.ClaimModerationItem{Type: entity.ModerationItemPost, ItemID: postID, Lease: 60 * time.Second}
	bus.MustDispatch(jonSnowCtx, claimJon)
	Expect(claimJon.Outcome).Equals("claimed")
	Expect(claimJon.Result.ClaimantUserID).Equals(jonSnow.ID)
	Expect(claimJon.Result.ExpiresAt.After(time.Now())).IsTrue()
	tokenJon := claimJon.Result.Token
	Expect(tokenJon).HasLen(40)

	claimArya := &cmd.ClaimModerationItem{Type: entity.ModerationItemPost, ItemID: postID, Lease: 60 * time.Second}
	err = bus.Dispatch(aryaStarkCtx, claimArya)
	heldErr := asClaimError(t, err)
	Expect(heldErr.Code).Equals(entity.ModerationClaimErrHeldByOther)
	Expect(heldErr.Claim).IsNotNil()
	Expect(heldErr.Claim.ClaimantUserID).Equals(jonSnow.ID)
	Expect(heldErr.Claim.ClaimantName).Equals("Jon Snow")
	Expect(heldErr.Claim.Token).Equals("") // the capability token is never leaked to the loser

	// Exactly one current claim row exists, owned by Jon with his token.
	var claimRow struct {
		ClaimantUserID int    `db:"claimant_user_id"`
		Token          string `db:"token"`
		Status         string `db:"status"`
	}
	Expect(trx.Get(&claimRow, `
		SELECT claimant_user_id, token, status FROM moderation_claims
		WHERE tenant_id = $1 AND item_type = 'post' AND item_id = $2`,
		demoTenant.ID, postID)).IsNil()
	Expect(claimRow.ClaimantUserID).Equals(jonSnow.ID)
	Expect(claimRow.Token).Equals(tokenJon)
	Expect(claimRow.Status).Equals(entity.ModerationClaimActive)

	// Audit: one claim by Jon and one denied attempt by Arya.
	Expect(countAuditEvents(t, demoTenant.ID, "post", postID, entity.ModerationAuditClaim)).Equals(1)
	Expect(countAuditEvents(t, demoTenant.ID, "post", postID, entity.ModerationAuditClaimDenied)).Equals(1)

	// The queue payload exposes the claim state; the token only to the claimant.
	itemForArya := findModerationItem(t, aryaStarkCtx, "post", postID)
	Expect(itemForArya).IsNotNil()
	Expect(itemForArya.Claim).IsNotNil()
	Expect(itemForArya.Claim.ClaimantUserID).Equals(jonSnow.ID)
	Expect(itemForArya.Claim.Token).Equals("")
	itemForJon := findModerationItem(t, jonSnowCtx, "post", postID)
	Expect(itemForJon.Claim).IsNotNil()
	Expect(itemForJon.Claim.Token).Equals(tokenJon)

	// --- Lease timeout: Jon's own submit now fails as expired. ---
	_, err = trx.Execute(`
		UPDATE moderation_claims SET expires_at = NOW() - INTERVAL '1 minute'
		WHERE tenant_id = $1 AND item_type = 'post' AND item_id = $2`,
		demoTenant.ID, postID)
	Expect(err).IsNil()

	expiredSubmit := &cmd.SubmitModerationDecision{
		Type: entity.ModerationItemPost, ItemID: postID,
		Decision: entity.ModerationDecisionApproved, ClaimToken: tokenJon,
	}
	err = bus.Dispatch(jonSnowCtx, expiredSubmit)
	expiredErr := asClaimError(t, err)
	Expect(expiredErr.Code).Equals(entity.ModerationClaimErrExpired)
	Expect(postApproved(t, postID)).IsFalse()
	Expect(countAuditEvents(t, demoTenant.ID, "post", postID, entity.ModerationAuditSubmitDenied)).Equals(1)

	// --- Arya takes over the expired lease. ---
	takeover := &cmd.ClaimModerationItem{Type: entity.ModerationItemPost, ItemID: postID, Lease: 120 * time.Second}
	bus.MustDispatch(aryaStarkCtx, takeover)
	Expect(takeover.Outcome).Equals("taken_over")
	Expect(takeover.Result.ClaimantUserID).Equals(aryaStark.ID)
	tokenArya := takeover.Result.Token
	Expect(tokenArya).NotEquals(tokenJon)
	Expect(countAuditEvents(t, demoTenant.ID, "post", postID, entity.ModerationAuditClaimTakeover)).Equals(1)

	// Jon's retry with the old token is rejected; the item stays pending.
	oldTokenRetry := &cmd.SubmitModerationDecision{
		Type: entity.ModerationItemPost, ItemID: postID,
		Decision: entity.ModerationDecisionApproved, ClaimToken: tokenJon,
	}
	err = bus.Dispatch(jonSnowCtx, oldTokenRetry)
	staleErr := asClaimError(t, err)
	Expect(staleErr.Code).Equals(entity.ModerationClaimErrInvalidToken)
	Expect(postApproved(t, postID)).IsFalse()

	// --- Arya conditionally approves with the new token and a note. ---
	auditBeforeRetry := countAllAuditEvents(t, demoTenant.ID, "post", postID)
	approve := &cmd.SubmitModerationDecision{
		Type: entity.ModerationItemPost, ItemID: postID,
		Decision: entity.ModerationDecisionApproved, ClaimToken: tokenArya,
		Note: "Reviewed after lease takeover",
	}
	bus.MustDispatch(aryaStarkCtx, approve)
	Expect(approve.Result).IsNotNil()
	Expect(approve.Result.Performed).IsTrue()
	Expect(approve.Result.Duplicate).IsFalse()
	Expect(approve.Result.Decision).Equals(entity.ModerationDecisionApproved)
	Expect(postApproved(t, postID)).IsTrue()

	// Claim is completed and the single decision audit carries the note.
	var completedRow struct {
		ClaimantUserID int    `db:"claimant_user_id"`
		Token          string `db:"token"`
		Status         string `db:"status"`
		Decision       string `db:"decision"`
	}
	Expect(trx.Get(&completedRow, `
		SELECT claimant_user_id, token, status, COALESCE(decision,'') AS decision
		FROM moderation_claims WHERE tenant_id = $1 AND item_type = 'post' AND item_id = $2`,
		demoTenant.ID, postID)).IsNil()
	Expect(completedRow.Status).Equals(entity.ModerationClaimCompleted)
	Expect(completedRow.Decision).Equals(entity.ModerationDecisionApproved)
	Expect(completedRow.ClaimantUserID).Equals(aryaStark.ID)
	Expect(completedRow.Token).Equals(tokenArya)
	Expect(countAuditEvents(t, demoTenant.ID, "post", postID, entity.ModerationAuditApprove)).Equals(1)

	var detail string
	Expect(trx.Scalar(&detail, `
		SELECT detail::text FROM moderation_audit_events
		WHERE tenant_id = $1 AND item_type = 'post' AND item_id = $2 AND action = 'approve'`,
		demoTenant.ID, postID)).IsNil()
	Expect(detail).ContainsSubstring("Reviewed after lease takeover")
	Expect(detail).ContainsSubstring(tokenArya)

	// --- Retry the same submit: one state change, one decision audit. ---
	retry := &cmd.SubmitModerationDecision{
		Type: entity.ModerationItemPost, ItemID: postID,
		Decision: entity.ModerationDecisionApproved, ClaimToken: tokenArya,
		Note: "Reviewed after lease takeover",
	}
	bus.MustDispatch(aryaStarkCtx, retry)
	Expect(retry.Result.Performed).IsFalse()
	Expect(retry.Result.Duplicate).IsTrue()
	Expect(retry.Result.Decision).Equals(entity.ModerationDecisionApproved)
	Expect(postApproved(t, postID)).IsTrue()
	Expect(countAuditEvents(t, demoTenant.ID, "post", postID, entity.ModerationAuditApprove)).Equals(1)
	Expect(countAllAuditEvents(t, demoTenant.ID, "post", postID)).Equals(auditBeforeRetry + 1)

	// --- Notification count: the approval task runs exactly once (as the
	// handler would only enqueue it for Performed=true) and adds the one
	// held-back new-post notification for Jon (Arya is the approver). ---
	approvedPostQ := &query.GetPostByID{PostID: postID}
	bus.MustDispatch(aryaStarkCtx, approvedPostQ)
	Expect(approvedPostQ.Result.IsApproved).IsTrue()
	runTaskInTestTx(t, trxCtx, tasks.NotifyAboutApprovedPost(approvedPostQ.Result, aryaStark.ID), staffOrigin)
	Expect(countNotificationsForPost(t, postID)).Equals(3) // 2 awaiting + 1 approval
	t.Logf("post %d final notifications = 3 (2 awaiting staff + 1 approved new-post)", postID)

	// A regular visitor can now see the approved post.
	visitorAfter := &query.GetPostByID{PostID: postID}
	bus.MustDispatch(aryaVisitorCtx, visitorAfter)
	Expect(visitorAfter.Result.IsApproved).IsTrue()

	// --- Comment path: current claimer declines, retry is idempotent. ---
	newComment := &cmd.AddNewComment{Post: approvedPostQ.Result, Content: "A pending comment"}
	bus.MustDispatch(sansaStarkCtx, newComment)
	commentID := newComment.Result.ID
	_, err = trx.Execute("UPDATE comments SET is_approved = false WHERE id = $1", commentID)
	Expect(err).IsNil()

	claimCommentJon := &cmd.ClaimModerationItem{Type: entity.ModerationItemComment, ItemID: commentID, Lease: 60 * time.Second}
	bus.MustDispatch(jonSnowCtx, claimCommentJon)
	tokenComment := claimCommentJon.Result.Token
	claimCommentArya := &cmd.ClaimModerationItem{Type: entity.ModerationItemComment, ItemID: commentID, Lease: 60 * time.Second}
	err = bus.Dispatch(aryaStarkCtx, claimCommentArya)
	Expect(asClaimError(t, err).Code).Equals(entity.ModerationClaimErrHeldByOther)

	declineComment := &cmd.SubmitModerationDecision{
		Type: entity.ModerationItemComment, ItemID: commentID,
		Decision: entity.ModerationDecisionDeclined, ClaimToken: tokenComment, Note: "Spam",
	}
	bus.MustDispatch(jonSnowCtx, declineComment)
	Expect(declineComment.Result.Performed).IsTrue()
	Expect(declineComment.Result.PostID).Equals(postID)
	var deletedAt dbx.NullTime
	Expect(trx.Scalar(&deletedAt, "SELECT deleted_at FROM comments WHERE id = $1", commentID)).IsNil()
	Expect(deletedAt.Valid).IsTrue()
	Expect(countAuditEvents(t, demoTenant.ID, "comment", commentID, entity.ModerationAuditDecline)).Equals(1)

	declineRetry := &cmd.SubmitModerationDecision{
		Type: entity.ModerationItemComment, ItemID: commentID,
		Decision: entity.ModerationDecisionDeclined, ClaimToken: tokenComment,
	}
	bus.MustDispatch(jonSnowCtx, declineRetry)
	Expect(declineRetry.Result.Duplicate).IsTrue()
	Expect(countAuditEvents(t, demoTenant.ID, "comment", commentID, entity.ModerationAuditDecline)).Equals(1)

	// --- Renewal keeps the token; release makes the item claimable again. ---
	releasePost := &cmd.AddNewPost{Title: "Release flow post", Description: "second pending item"}
	bus.MustDispatch(sansaStarkCtx, releasePost)
	releaseID := releasePost.Result.ID
	_, err = trx.Execute("UPDATE posts SET is_approved = false WHERE id = $1", releaseID)
	Expect(err).IsNil()

	claimRelease1 := &cmd.ClaimModerationItem{Type: "post", ItemID: releaseID, Lease: 60 * time.Second}
	bus.MustDispatch(jonSnowCtx, claimRelease1)
	renew := &cmd.ClaimModerationItem{Type: "post", ItemID: releaseID, Lease: 60 * time.Second}
	bus.MustDispatch(jonSnowCtx, renew)
	Expect(renew.Outcome).Equals("renewed")
	Expect(renew.Result.Token).Equals(claimRelease1.Result.Token)

	release := &cmd.ReleaseModerationClaim{Type: "post", ItemID: releaseID, Token: claimRelease1.Result.Token}
	bus.MustDispatch(jonSnowCtx, release)
	Expect(release.Result).IsTrue()
	var releaseStatus string
	Expect(trx.Scalar(&releaseStatus, "SELECT status FROM moderation_claims WHERE tenant_id=$1 AND item_type='post' AND item_id=$2",
		demoTenant.ID, releaseID)).IsNil()
	Expect(releaseStatus).Equals(entity.ModerationClaimReleased)

	reclaimByArya := &cmd.ClaimModerationItem{Type: "post", ItemID: releaseID, Lease: 60 * time.Second}
	bus.MustDispatch(aryaStarkCtx, reclaimByArya)
	Expect(reclaimByArya.Outcome).Equals("claimed")
	Expect(reclaimByArya.Result.ClaimantUserID).Equals(aryaStark.ID)

	t.Log("moderation lease scenario verified: claim race, expiry takeover, stale retry rejection, idempotent decision, audit and notification counts")
}

// TestModerationLease_ConcurrentClaimSingleWinner runs two real goroutines
// with independent database transactions claiming the same item at once and
// asserts the unique constraint / lease guard yields exactly one winner.
func TestModerationLease_ConcurrentClaimSingleWinner(t *testing.T) {
	trxCtx := SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	_, err := trx.Execute("UPDATE users SET role = $1 WHERE id = $2 AND tenant_id = $3",
		enum.RoleCollaborator, aryaStark.ID, demoTenant.ID)
	Expect(err).IsNil()

	// Create and commit a dedicated pending item so the independent race
	// transactions can both see it (the harness test transaction rolls back).
	seedTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	seedCtx := withUser(context.WithValue(trxCtx, app.TransactionCtxKey, seedTrx), sansaStark)
	seedPost := &cmd.AddNewPost{Title: "Concurrent claim race", Description: "seen by two transactions"}
	bus.MustDispatch(seedCtx, seedPost)
	raceItemID := seedPost.Result.ID
	_, err = seedTrx.Execute("UPDATE posts SET is_approved = false WHERE id = $1", raceItemID)
	Expect(err).IsNil()
	Expect(seedTrx.Commit()).IsNil()
	defer cleanupCommittedRaceItem(raceItemID)

	trxJon, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	trxAry, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	ctxJon := withUser(context.WithValue(trxCtx, app.TransactionCtxKey, trxJon), jonSnow)
	ctxAry := withUser(context.WithValue(trxCtx, app.TransactionCtxKey, trxAry), aryaStark)

	type raceOutcome struct {
		who string
		cmd *cmd.ClaimModerationItem
		err error
		trx *dbx.Trx
	}
	results := make(chan raceOutcome, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		c := &cmd.ClaimModerationItem{Type: entity.ModerationItemPost, ItemID: raceItemID, Lease: 60 * time.Second}
		err := bus.Dispatch(ctxJon, c)
		results <- raceOutcome{who: "jon", cmd: c, err: err, trx: trxJon}
	}()
	go func() {
		defer wg.Done()
		c := &cmd.ClaimModerationItem{Type: entity.ModerationItemPost, ItemID: raceItemID, Lease: 60 * time.Second}
		err := bus.Dispatch(ctxAry, c)
		results <- raceOutcome{who: "arya", cmd: c, err: err, trx: trxAry}
	}()

	// The first dispatcher to return is the statement that won the insert;
	// commit its transaction so the blocked competitor can resolve.
	first := <-results
	if first.err == nil {
		Expect(first.cmd.Outcome).Equals("claimed")
		Expect(first.trx.Commit()).IsNil()
	} else {
		_ = first.trx.Rollback()
	}
	second := <-results
	wg.Wait()
	if second.err == nil {
		Expect(second.trx.Commit()).IsNil()
	} else {
		_ = second.trx.Rollback()
	}

	var winners, losers int
	var winnerID int
	for _, r := range []raceOutcome{first, second} {
		if r.err == nil {
			winners++
			winnerID = r.cmd.Result.ClaimantUserID
			Expect(r.cmd.Outcome).Equals("claimed")
		} else {
			losers++
			ce := asClaimError(t, r.err)
			Expect(ce.Code).Equals(entity.ModerationClaimErrHeldByOther)
		}
	}
	Expect(winners).Equals(1)
	Expect(losers).Equals(1)
	Expect(winnerID == jonSnow.ID || winnerID == aryaStark.ID).IsTrue()

	var claimCount int
	err = dbx.Connection().QueryRow(`
		SELECT COUNT(*) FROM moderation_claims
		WHERE tenant_id = $1 AND item_type = 'post' AND item_id = $2`,
		demoTenant.ID, raceItemID).Scan(&claimCount)
	Expect(err).IsNil()
	Expect(claimCount).Equals(1)

	var dbClaimant int
	err = dbx.Connection().QueryRow(`
		SELECT claimant_user_id FROM moderation_claims
		WHERE tenant_id = $1 AND item_type = 'post' AND item_id = $2`,
		demoTenant.ID, raceItemID).Scan(&dbClaimant)
	Expect(err).IsNil()
	Expect(dbClaimant).Equals(winnerID)
	t.Logf("concurrent claim race on post %d: winner user %d, exactly one claim row", raceItemID, winnerID)
}

// cleanupCommittedRaceItem removes the committed race fixture and its rows.
func cleanupCommittedRaceItem(postID int) {
	conn := dbx.Connection()
	_, _ = conn.Exec("DELETE FROM moderation_audit_events WHERE item_type = 'post' AND item_id = $1", postID)
	_, _ = conn.Exec("DELETE FROM moderation_claims WHERE item_type = 'post' AND item_id = $1", postID)
	_, _ = conn.Exec("DELETE FROM post_subscribers WHERE post_id = $1", postID)
	_, _ = conn.Exec("DELETE FROM notifications WHERE post_id = $1", postID)
	_, _ = conn.Exec("DELETE FROM posts WHERE id = $1", postID)
}
