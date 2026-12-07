package postgres_test

import (
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
)

// newDeclinedPost creates a post as Arya and declines it during moderation as Jon
func newDeclinedPost(t *testing.T, title string) *entity.Post {
	newPost := &cmd.AddNewPost{Title: title, Description: "with this description"}
	bus.MustDispatch(aryaStarkCtx, newPost)

	_, err := trx.Execute("UPDATE posts SET is_approved = false WHERE id = $1", newPost.Result.ID)
	Expect(err).IsNil()

	bus.MustDispatch(jonSnowCtx, &cmd.DeclinePost{PostID: newPost.Result.ID})

	getPost := &query.GetPostByID{PostID: newPost.Result.ID}
	bus.MustDispatch(jonSnowCtx, getPost)
	return getPost.Result
}

func TestAppealStorage_DeclineRecordsModerator(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post := newDeclinedPost(t, "A post to be declined")

	Expect(post.Status).Equals(enum.PostDeleted)
	Expect(post.IsApproved).IsFalse()
	Expect(post.ModerationDeclinedBy).IsNotNil()
	Expect(*post.ModerationDeclinedBy).Equals(jonSnow.ID)
}

func TestAppealStorage_SubmitWithdrawAndDuplicate(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post := newDeclinedPost(t, "A post to appeal")

	submit := &cmd.SubmitAppeal{Post: post, Reason: "I have more context to share"}
	bus.MustDispatch(aryaStarkCtx, submit)
	Expect(submit.Result.Status).Equals(enum.AppealPending)
	Expect(submit.Result.OriginalResponse).Equals("Post declined during moderation")
	Expect(submit.Result.DeclinedBy).IsNotNil()
	Expect(submit.Result.DeclinedBy.ID).Equals(jonSnow.ID)

	// A post gets exactly one appeal: a second submission conflicts
	second := &cmd.SubmitAppeal{Post: post, Reason: "Let me try again"}
	err := bus.Dispatch(aryaStarkCtx, second)
	Expect(errors.Cause(err)).Equals(app.ErrConflict)

	// Someone else cannot withdraw the author's appeal
	notAuthor := &cmd.WithdrawAppeal{PostID: post.ID}
	bus.MustDispatch(jonSnowCtx, notAuthor)
	Expect(notAuthor.Result).IsFalse()

	// The author withdraws it; the appeal is kept as withdrawn, not deleted
	withdraw := &cmd.WithdrawAppeal{PostID: post.ID}
	bus.MustDispatch(aryaStarkCtx, withdraw)
	Expect(withdraw.Result).IsTrue()

	// Withdrawing twice does nothing
	withdrawAgain := &cmd.WithdrawAppeal{PostID: post.ID}
	bus.MustDispatch(aryaStarkCtx, withdrawAgain)
	Expect(withdrawAgain.Result).IsFalse()

	getAppeal := &query.GetAppealByPost{PostID: post.ID}
	bus.MustDispatch(jonSnowCtx, getAppeal)
	Expect(getAppeal.Result.Status).Equals(enum.AppealWithdrawn)
	Expect(getAppeal.Result.ResolvedAt).IsNotNil()

	// A withdrawn appeal still counts as the post's one appeal
	afterWithdraw := &cmd.SubmitAppeal{Post: post, Reason: "One more try"}
	err = bus.Dispatch(aryaStarkCtx, afterWithdraw)
	Expect(errors.Cause(err)).Equals(app.ErrConflict)
}

func TestAppealStorage_ResolveOnlyOnce(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post := newDeclinedPost(t, "A post to rule on")

	submit := &cmd.SubmitAppeal{Post: post, Reason: "Please reconsider"}
	bus.MustDispatch(aryaStarkCtx, submit)

	// Two moderators rule on the same appeal: only the first ruling is accepted
	first := &cmd.ResolveAppeal{AppealID: submit.Result.ID, Approve: false}
	bus.MustDispatch(jonSnowCtx, first)
	Expect(first.Result).IsTrue()

	second := &cmd.ResolveAppeal{AppealID: submit.Result.ID, Approve: true}
	bus.MustDispatch(jonSnowCtx, second)
	Expect(second.Result).IsFalse()

	getAppeal := &query.GetAppealByPost{PostID: post.ID}
	bus.MustDispatch(jonSnowCtx, getAppeal)
	Expect(getAppeal.Result.Status).Equals(enum.AppealUpheld)
	Expect(getAppeal.Result.ResolvedBy).IsNotNil()
	Expect(getAppeal.Result.ResolvedBy.ID).Equals(jonSnow.ID)

	// The original moderation record is not overwritten by the ruling
	getPost := &query.GetPostByID{PostID: post.ID}
	bus.MustDispatch(jonSnowCtx, getPost)
	Expect(getPost.Result.ModerationDeclinedBy).IsNotNil()
	Expect(*getPost.Result.ModerationDeclinedBy).Equals(jonSnow.ID)
	Expect(getPost.Result.Status).Equals(enum.PostDeleted)
	Expect(getPost.Result.IsApproved).IsFalse()
}

func TestAppealStorage_ApprovedAppealRestoresPost(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post := newDeclinedPost(t, "A post to restore")

	submit := &cmd.SubmitAppeal{Post: post, Reason: "This was a mistake"}
	bus.MustDispatch(aryaStarkCtx, submit)

	resolve := &cmd.ResolveAppeal{AppealID: submit.Result.ID, Approve: true}
	bus.MustDispatch(jonSnowCtx, resolve)
	Expect(resolve.Result).IsTrue()

	bus.MustDispatch(jonSnowCtx, &cmd.RestoreDeclinedPost{PostID: post.ID})

	getPost := &query.GetPostByID{PostID: post.ID}
	bus.MustDispatch(jonSnowCtx, getPost)
	Expect(getPost.Result.Status).Equals(enum.PostOpen)
	Expect(getPost.Result.IsApproved).IsTrue()
	Expect(getPost.Result.Response).IsNil()

	// The original moderation record survives the restore
	Expect(getPost.Result.ModerationDeclinedBy).IsNotNil()
	Expect(*getPost.Result.ModerationDeclinedBy).Equals(jonSnow.ID)

	getAppeal := &query.GetAppealByPost{PostID: post.ID}
	bus.MustDispatch(jonSnowCtx, getAppeal)
	Expect(getAppeal.Result.Status).Equals(enum.AppealApproved)
	Expect(getAppeal.Result.OriginalResponse).Equals("Post declined during moderation")
}

func TestAppealStorage_PendingAppealsQueue(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post1 := newDeclinedPost(t, "First appealed post")
	post2 := newDeclinedPost(t, "Second appealed post")

	submit1 := &cmd.SubmitAppeal{Post: post1, Reason: "Reason one"}
	bus.MustDispatch(aryaStarkCtx, submit1)
	submit2 := &cmd.SubmitAppeal{Post: post2, Reason: "Reason two"}
	bus.MustDispatch(aryaStarkCtx, submit2)

	pending := &query.GetPendingAppeals{}
	bus.MustDispatch(jonSnowCtx, pending)
	Expect(pending.Result).HasLen(2)
	Expect(pending.Result[0].PostTitle).Equals("First appealed post")
	Expect(pending.Result[0].Appeal.Reason).Equals("Reason one")
	Expect(pending.Result[0].Appeal.DeclinedBy.ID).Equals(jonSnow.ID)
	Expect(pending.Result[1].PostTitle).Equals("Second appealed post")

	count := &query.GetPendingAppealCount{}
	bus.MustDispatch(jonSnowCtx, count)
	Expect(count.Result).Equals(2)

	// Resolved appeals leave the queue
	resolve := &cmd.ResolveAppeal{AppealID: submit1.Result.ID, Approve: false}
	bus.MustDispatch(jonSnowCtx, resolve)

	pending = &query.GetPendingAppeals{}
	bus.MustDispatch(jonSnowCtx, pending)
	Expect(pending.Result).HasLen(1)
	Expect(pending.Result[0].PostTitle).Equals("Second appealed post")

	count = &query.GetPendingAppealCount{}
	bus.MustDispatch(jonSnowCtx, count)
	Expect(count.Result).Equals(1)
}

func TestAppealStorage_DeclinedPostVisibility(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	post := newDeclinedPost(t, "A declined post stays reachable")

	// The author can still open their declined post
	byAuthor := &query.GetPostByNumber{Number: post.Number}
	bus.MustDispatch(aryaStarkCtx, byAuthor)
	Expect(byAuthor.Result.ID).Equals(post.ID)

	// Staff can open it to review an appeal
	byStaff := &query.GetPostByNumber{Number: post.Number}
	bus.MustDispatch(jonSnowCtx, byStaff)
	Expect(byStaff.Result.ID).Equals(post.ID)

	// Another regular user cannot see it
	byOther := &query.GetPostByNumber{Number: post.Number}
	err := bus.Dispatch(sansaStarkCtx, byOther)
	Expect(errors.Cause(err)).Equals(app.ErrNotFound)

	// Anonymous visitors cannot see it
	byAnon := &query.GetPostByNumber{Number: post.Number}
	err = bus.Dispatch(demoTenantCtx, byAnon)
	Expect(errors.Cause(err)).Equals(app.ErrNotFound)

	// Declined posts stay out of listings, even for their author
	search := &query.SearchPosts{MyPostsOnly: true}
	bus.MustDispatch(aryaStarkCtx, search)
	for _, p := range search.Result {
		Expect(p.ID).NotEquals(post.ID)
	}
}
