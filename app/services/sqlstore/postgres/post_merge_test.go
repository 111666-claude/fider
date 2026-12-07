package postgres_test

import (
	"context"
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
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/services/sqlstore/postgres"
)

// TestPostMerge_ThreeVotersOneOverlap verifies the headline scenario:
// three voters on the duplicate/source post, one of them (Jon Snow) also voted
// on the main post. After the merge the main post counts each user once (3),
// migrated comments keep author and timestamp and carry an origin pointer to
// the old post, the old post exposes the main post as its redirect target, and
// repeated merges / reverse cycles / self merges are rejected without changing
// either post.
func TestPostMerge_ThreeVotersOneOverlap(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Main post (#1) and the duplicate post (#2), already linked as duplicate.
	mainPost := &cmd.AddNewPost{Title: "Add dark mode to the editor", Description: "We need a dark theme."}
	bus.MustDispatch(jonSnowCtx, mainPost)

	duplicatePost := &cmd.AddNewPost{Title: "Dark mode please", Description: "Same request."}
	bus.MustDispatch(aryaStarkCtx, duplicatePost)

	// Jon voted on BOTH posts (the overlapping voter); Arya and Sansa only on the duplicate.
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: mainPost.Result, User: jonSnow})
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: duplicatePost.Result, User: jonSnow})
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: duplicatePost.Result, User: aryaStark})
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: duplicatePost.Result, User: sansaStark})

	// Two comments on the duplicate with fixed, staggered timestamps so order
	// and preserved author/time can be asserted exactly.
	earlier := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	later := earlier.Add(2 * time.Hour)
	_, err := trx.Execute(`
		INSERT INTO comments (tenant_id, post_id, parent_id, content, user_id, created_at, is_approved)
		VALUES (1, $1, NULL, 'Earlier comment from Arya', $2, $3, true)
	`, duplicatePost.Result.ID, aryaStark.ID, earlier)
	Expect(err).IsNil()
	_, err = trx.Execute(`
		INSERT INTO comments (tenant_id, post_id, parent_id, content, user_id, created_at, is_approved)
		VALUES (1, $1, NULL, 'Later comment from Sansa', $2, $3, true)
	`, duplicatePost.Result.ID, sansaStark.ID, later)
	Expect(err).IsNil()

	// The two posts were already marked as duplicates through the existing flow.
	bus.MustDispatch(jonSnowCtx, &cmd.MarkPostAsDuplicate{
		Post:     duplicatePost.Result,
		Original: mainPost.Result,
	})

	// Perform the merge.
	merge := &cmd.MergePosts{Source: duplicatePost.Result, Target: mainPost.Result}
	Expect(bus.Dispatch(jonSnowCtx, merge)).IsNil()
	Expect(merge.CommentsMoved).Equals(int64(2))
	Expect(merge.SourceVotesRemoved).Equals(int64(3))

	// Main post: exactly the three distinct voters (Jon counted once despite
	// voting on both posts).
	getMain := &query.GetPostByID{PostID: mainPost.Result.ID}
	bus.MustDispatch(jonSnowCtx, getMain)
	Expect(getMain.Result.VotesCount).Equals(3)
	Expect(getMain.Result.CommentsCount).Equals(2)

	listVotes := &query.ListPostVotes{PostID: mainPost.Result.ID}
	bus.MustDispatch(jonSnowCtx, listVotes)
	Expect(listVotes.Result).HasLen(3)
	voterIDList := make([]int, 0, len(listVotes.Result))
	for _, vote := range listVotes.Result {
		voterIDList = append(voterIDList, vote.User.ID)
	}
	Expect(voterIDList).ContainsOnly([]int{jonSnow.ID, aryaStark.ID, sansaStark.ID})

	// Duplicate/old post now points at the main post for the old-link redirect.
	getOld := &query.GetPostByNumber{Number: duplicatePost.Result.Number}
	bus.MustDispatch(aryaStarkCtx, getOld)
	Expect(getOld.Result.Status).Equals(enum.PostDuplicate)
	Expect(getOld.Result.MergedInto).IsNotNil()
	Expect(getOld.Result.MergedInto.Number).Equals(mainPost.Result.Number)
	Expect(getOld.Result.MergedInto.Slug).Equals(mainPost.Result.Slug)
	Expect(getOld.Result.Response.Original.Number).Equals(mainPost.Result.Number)
	Expect(getOld.Result.VotesCount).Equals(0)

	oldLink := fmt.Sprintf("/posts/%d/%s", getOld.Result.MergedInto.Number, getOld.Result.MergedInto.Slug)
	Expect(oldLink).Equals(fmt.Sprintf("/posts/%d/%s", mainPost.Result.Number, mainPost.Result.Slug))

	// Comments now live on the main post, newest first, with original authors,
	// timestamps and a traceable origin to the old post.
	listComments := &query.GetCommentsByPost{Post: getMain.Result}
	bus.MustDispatch(jonSnowCtx, listComments)
	Expect(listComments.Result).HasLen(2)

	Expect(listComments.Result[0].Content).Equals("Later comment from Sansa")
	Expect(listComments.Result[0].User.ID).Equals(sansaStark.ID)
	Expect(listComments.Result[0].CreatedAt.Equal(later)).IsTrue()
	Expect(listComments.Result[0].OriginPost).IsNotNil()
	Expect(listComments.Result[0].OriginPost.Number).Equals(duplicatePost.Result.Number)
	Expect(listComments.Result[0].OriginPost.Slug).Equals(duplicatePost.Result.Slug)

	Expect(listComments.Result[1].Content).Equals("Earlier comment from Arya")
	Expect(listComments.Result[1].User.ID).Equals(aryaStark.ID)
	Expect(listComments.Result[1].CreatedAt.Equal(earlier)).IsTrue()
	Expect(listComments.Result[1].OriginPost).IsNotNil()
	Expect(listComments.Result[1].OriginPost.Number).Equals(duplicatePost.Result.Number)

	// The old post has no comments left.
	oldComments := &query.GetCommentsByPost{Post: getOld.Result}
	bus.MustDispatch(jonSnowCtx, oldComments)
	Expect(oldComments.Result).HasLen(0)

	// Repeating the same merge is rejected and leaves the consolidated state intact.
	repeat := &cmd.MergePosts{Source: duplicatePost.Result, Target: mainPost.Result}
	err = bus.Dispatch(jonSnowCtx, repeat)
	Expect(err).IsNotNil()
	Expect(errors.Cause(err)).Equals(app.ErrPostAlreadyMerged)

	getMainAgain := &query.GetPostByID{PostID: mainPost.Result.ID}
	bus.MustDispatch(jonSnowCtx, getMainAgain)
	Expect(getMainAgain.Result.VotesCount).Equals(3)
	Expect(getMainAgain.Result.CommentsCount).Equals(2)

	// Merging the main post back into the old duplicate closes a cycle and is rejected.
	reverse := &cmd.MergePosts{Source: getMain.Result, Target: getOld.Result}
	err = bus.Dispatch(jonSnowCtx, reverse)
	Expect(err).IsNotNil()
	Expect(errors.Cause(err)).Equals(app.ErrMergeCycle)

	// Self merge is rejected.
	self := &cmd.MergePosts{Source: mainPost.Result, Target: mainPost.Result}
	err = bus.Dispatch(jonSnowCtx, self)
	Expect(err).IsNotNil()
	Expect(errors.Cause(err)).Equals(app.ErrMergeSelf)

	// Failed attempts changed nothing: main post still has 3 votes and 2 comments.
	bus.MustDispatch(jonSnowCtx, getMainAgain)
	Expect(getMainAgain.Result.VotesCount).Equals(3)
	Expect(getMainAgain.Result.CommentsCount).Equals(2)
}

// TestPostMerge_DeduplicatesVotesWithoutPriorCopy covers the state described in
// the task: the posts are marked duplicate (pointer only) but the source votes
// were never copied to the main post. The merge itself must collapse the
// overlapping voter so the main count is the size of the union (3), not the sum.
func TestPostMerge_DeduplicatesVotesWithoutPriorCopy(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	mainPost := &cmd.AddNewPost{Title: "Main idea", Description: "main"}
	bus.MustDispatch(jonSnowCtx, mainPost)
	sourcePost := &cmd.AddNewPost{Title: "Duplicate idea", Description: "dupe"}
	bus.MustDispatch(aryaStarkCtx, sourcePost)

	// Jon voted on the main post and on the source; Arya and Sansa only on source.
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: mainPost.Result, User: jonSnow})
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: sourcePost.Result, User: jonSnow})
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: sourcePost.Result, User: aryaStark})
	bus.MustDispatch(jonSnowCtx, &cmd.AddVote{Post: sourcePost.Result, User: sansaStark})

	// Mark the source as duplicate of the main via the pointer only (no vote copy).
	_, err := trx.Execute(`
		UPDATE posts
		SET status = $3, original_id = $2, response = '', response_date = now(), response_user_id = $4
		WHERE id = $1 AND tenant_id = 1
	`, sourcePost.Result.ID, mainPost.Result.ID, enum.PostDuplicate, jonSnow.ID)
	Expect(err).IsNil()

	merge := &cmd.MergePosts{Source: sourcePost.Result, Target: mainPost.Result}
	Expect(bus.Dispatch(jonSnowCtx, merge)).IsNil()
	// All three source voters are new to the target except Jon, who already had a row.
	Expect(merge.TargetVotesAdded).Equals(int64(2))
	Expect(merge.SourceVotesRemoved).Equals(int64(3))

	getMain := &query.GetPostByID{PostID: mainPost.Result.ID}
	bus.MustDispatch(jonSnowCtx, getMain)
	Expect(getMain.Result.VotesCount).Equals(3)

	listVotes := &query.ListPostVotes{PostID: mainPost.Result.ID}
	bus.MustDispatch(jonSnowCtx, listVotes)
	Expect(listVotes.Result).HasLen(3)

	getSource := &query.GetPostByID{PostID: sourcePost.Result.ID}
	bus.MustDispatch(jonSnowCtx, getSource)
	Expect(getSource.Result.VotesCount).Equals(0)
	Expect(getSource.Result.MergedInto).IsNotNil()
}

// TestPostMerge_ConcurrentComment verifies that a comment created while the
// merge is in flight is not lost and ends up on the main post with its origin
// trace. Merge and comment run in independent committed transactions, matching
// separate HTTP requests; the row locks plus merge-aware comment routing make
// both interleavings converge on the main post.
func TestPostMerge_ConcurrentComment(t *testing.T) {
	RegisterT(t)
	bus.Init(postgres.Service{})
	ResetDatabase()
	defer ResetDatabase()

	// Standalone transactions bypass SetupDatabaseTest, so attach the same
	// request value the harness provides: user/avatar URL building reads it.
	reqURL, _ := url.Parse("http://demo.test.fider.io")
	baseCtx := context.WithValue(context.Background(), app.RequestCtxKey, web.Request{URL: reqURL})

	// Fixtures live in their own committed transaction so the concurrent
	// transactions below can see them.
	fxTrx, err := dbx.BeginTx(baseCtx)
	Expect(err).IsNil()
	fxCtx := context.WithValue(baseCtx, app.TransactionCtxKey, fxTrx)
	fxCtx = withTenant(fxCtx, demoTenant)
	fxCtx = withUser(fxCtx, jonSnow)

	mainPost := &cmd.AddNewPost{Title: "Concurrent merge main", Description: "main"}
	bus.MustDispatch(fxCtx, mainPost)
	sourcePost := &cmd.AddNewPost{Title: "Concurrent merge duplicate", Description: "dupe"}
	bus.MustDispatch(withUser(fxCtx, aryaStark), sourcePost)
	bus.MustDispatch(fxCtx, &cmd.AddVote{Post: mainPost.Result, User: jonSnow})
	bus.MustDispatch(fxCtx, &cmd.AddVote{Post: sourcePost.Result, User: jonSnow})
	bus.MustDispatch(fxCtx, &cmd.AddVote{Post: sourcePost.Result, User: aryaStark})
	bus.MustDispatch(fxCtx, &cmd.AddVote{Post: sourcePost.Result, User: sansaStark})
	bus.MustDispatch(fxCtx, &cmd.MarkPostAsDuplicate{Post: sourcePost.Result, Original: mainPost.Result})
	bus.MustDispatch(withUser(fxCtx, aryaStark), &cmd.AddNewComment{
		Post:    sourcePost.Result,
		Content: "Comment before the concurrent merge",
	})
	Expect(fxTrx.Commit()).IsNil()

	mergeTrx, err := dbx.BeginTx(baseCtx)
	Expect(err).IsNil()
	t.Cleanup(func() { _ = mergeTrx.Rollback() })
	mergeCtx := context.WithValue(baseCtx, app.TransactionCtxKey, mergeTrx)
	mergeCtx = withTenant(mergeCtx, demoTenant)
	mergeCtx = withUser(mergeCtx, jonSnow)
	mergeCmd := &cmd.MergePosts{Source: sourcePost.Result, Target: mainPost.Result}

	commentTrx, err := dbx.BeginTx(baseCtx)
	Expect(err).IsNil()
	t.Cleanup(func() { _ = commentTrx.Rollback() })
	commentCtx := context.WithValue(baseCtx, app.TransactionCtxKey, commentTrx)
	commentCtx = withTenant(commentCtx, demoTenant)
	commentCtx = withUser(commentCtx, aryaStark)
	commentCmd := &cmd.AddNewComment{
		Post:    &entity.Post{ID: sourcePost.Result.ID},
		Content: "Concurrent comment arriving during merge",
	}

	var wg sync.WaitGroup
	var mergeErr, commentErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		mergeErr = bus.Dispatch(mergeCtx, mergeCmd)
		if mergeErr == nil {
			mergeErr = mergeTrx.Commit()
		} else {
			_ = mergeTrx.Rollback()
		}
	}()
	go func() {
		defer wg.Done()
		commentErr = bus.Dispatch(commentCtx, commentCmd)
		if commentErr == nil {
			commentErr = commentTrx.Commit()
		} else {
			_ = commentTrx.Rollback()
		}
	}()
	wg.Wait()

	Expect(mergeErr).IsNil()
	Expect(commentErr).IsNil()
	Expect(commentCmd.Result).IsNotNil()

	// Read the final state through a fresh transaction.
	readTrx, err := dbx.BeginTx(baseCtx)
	Expect(err).IsNil()
	readCtx := context.WithValue(baseCtx, app.TransactionCtxKey, readTrx)
	readCtx = withTenant(readCtx, demoTenant)
	readCtx = withUser(readCtx, jonSnow)
	defer func() { _ = readTrx.Rollback() }()

	getMain := &query.GetPostByID{PostID: mainPost.Result.ID}
	bus.MustDispatch(readCtx, getMain)
	Expect(getMain.Result.VotesCount).Equals(3)

	listComments := &query.GetCommentsByPost{Post: getMain.Result}
	bus.MustDispatch(readCtx, listComments)
	Expect(listComments.Result).HasLen(2)

	concurrent := []*entity.Comment{}
	for _, c := range listComments.Result {
		if c.Content == "Concurrent comment arriving during merge" {
			concurrent = append(concurrent, c)
		}
	}
	// Exactly one copy of the concurrent comment, on the main post, with origin trace.
	Expect(concurrent).HasLen(1)
	Expect(concurrent[0].User.ID).Equals(aryaStark.ID)
	Expect(concurrent[0].OriginPost).IsNotNil()
	Expect(concurrent[0].OriginPost.Number).Equals(sourcePost.Result.Number)

	// The pre-existing comment was moved as well.
	foundPre := false
	for _, c := range listComments.Result {
		if c.Content == "Comment before the concurrent merge" {
			foundPre = true
			Expect(c.User.ID).Equals(aryaStark.ID)
			Expect(c.OriginPost).IsNotNil()
		}
	}
	Expect(foundPre).IsTrue()

	getSource := &query.GetPostByID{PostID: sourcePost.Result.ID}
	bus.MustDispatch(readCtx, getSource)
	Expect(getSource.Result.MergedInto).IsNotNil()
}
