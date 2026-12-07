package postgres_test

import (
	"sync"
	"testing"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
)

// scopeFixture bundles the payment/logistics tags, their posts and a
// payment-scoped collaborator used by the moderation scope tests.
type scopeFixture struct {
	paymentTag    *entity.Tag
	logisticsTag  *entity.Tag
	paymentPost   *entity.Post
	logisticsPost *entity.Post
	moderator     *entity.User
}

// setupPaymentLogisticsFixture creates two tags ("payment", "logistics"), two
// posts each carrying one of them, and a collaborator (Sansa) whose scope is
// limited to the payment tag.
func setupPaymentLogisticsFixture(t *testing.T) scopeFixture {
	t.Helper()

	Expect(bus.Dispatch(jonSnowCtx, &cmd.AddNewTag{Name: "Payment", Color: "FF0000", IsPublic: true})).IsNil()
	paymentTag := mustTagBySlug(t, "payment")
	Expect(bus.Dispatch(jonSnowCtx, &cmd.AddNewTag{Name: "Logistics", Color: "00FF00", IsPublic: true})).IsNil()
	logisticsTag := mustTagBySlug(t, "logistics")

	// Both posts are authored by Arya so that Sansa, the scoped moderator, is
	// never the author: the "author sees their own pending post" exception must
	// not mask the tag-scope behaviour under test.
	paymentAdd := &cmd.AddNewPost{Title: "Payment failed at checkout", Description: "payment issue"}
	Expect(bus.Dispatch(aryaStarkCtx, paymentAdd)).IsNil()
	paymentPost := paymentAdd.Result
	logisticsAdd := &cmd.AddNewPost{Title: "Parcel never arrived", Description: "logistics issue"}
	Expect(bus.Dispatch(aryaStarkCtx, logisticsAdd)).IsNil()
	logisticsPost := logisticsAdd.Result

	Expect(bus.Dispatch(jonSnowCtx, &cmd.AssignTag{Tag: paymentTag, Post: paymentPost})).IsNil()
	Expect(bus.Dispatch(jonSnowCtx, &cmd.AssignTag{Tag: logisticsTag, Post: logisticsPost})).IsNil()

	// Sansa becomes the payment-scoped moderator.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.ChangeUserRole{UserID: sansaStark.ID, Role: enum.RoleCollaborator})).IsNil()
	getMod := &query.GetUserByID{UserID: sansaStark.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, getMod)).IsNil()
	moderator := getMod.Result

	Expect(bus.Dispatch(jonSnowCtx, &cmd.SetModerationScope{
		UserID: moderator.ID, TagIDs: []int{paymentTag.ID},
	})).IsNil()

	// Reload the posts so their Tags reflect the assignments above.
	getPayment := &query.GetPostByID{PostID: paymentPost.ID}
	Expect(bus.Dispatch(demoTenantCtx, getPayment)).IsNil()
	getLogistics := &query.GetPostByID{PostID: logisticsPost.ID}
	Expect(bus.Dispatch(demoTenantCtx, getLogistics)).IsNil()

	return scopeFixture{
		paymentTag:    paymentTag,
		logisticsTag:  logisticsTag,
		paymentPost:   getPayment.Result,
		logisticsPost: getLogistics.Result,
		moderator:     moderator,
	}
}

func mustTagBySlug(t *testing.T, slug string) *entity.Tag {
	t.Helper()
	getTag := &query.GetTagBySlug{Slug: slug}
	Expect(bus.Dispatch(demoTenantCtx, getTag)).IsNil()
	return getTag.Result
}

func TestModerationScope_SetAndGet(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)

	scope := &query.GetModerationScope{UserID: f.moderator.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).HasLen(1)
	Expect(scope.Result[0].ID).Equals(f.paymentTag.ID)

	// Replacing the scope with both tags returns the new, full set.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.SetModerationScope{
		UserID: f.moderator.ID,
		TagIDs: []int{f.paymentTag.ID, f.logisticsTag.ID},
	})).IsNil()
	scope = &query.GetModerationScope{UserID: f.moderator.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).HasLen(2)

	// Clearing the scope (empty list) makes the moderator tenant-wide again.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.SetModerationScope{UserID: f.moderator.ID, TagIDs: []int{}})).IsNil()
	scope = &query.GetModerationScope{UserID: f.moderator.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).IsNil()
}

func TestModerationScope_UnscopedCollaboratorStaysTenantWide(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Arya is promoted but never given a scope.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.ChangeUserRole{UserID: aryaStark.ID, Role: enum.RoleCollaborator})).IsNil()
	getArya := &query.GetUserByID{UserID: aryaStark.ID, TenantID: demoTenant.ID}
	Expect(bus.Dispatch(demoTenantCtx, getArya)).IsNil()

	scope := &query.GetModerationScope{UserID: getArya.Result.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).IsNil()
	Expect(getArya.Result.HasModerationScope()).IsFalse()
}

func TestModerationScope_CanModeratePost(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)
	f.moderator.ModerationTagIDs = []int{f.paymentTag.ID}
	f.moderator.ModerationTagSlugs = []string{f.paymentTag.Slug}

	// The payment-scoped moderator reaches the payment post but not logistics.
	Expect(f.moderator.CanModeratePost(f.paymentPost)).IsTrue()
	Expect(f.moderator.CanModeratePost(f.logisticsPost)).IsFalse()

	// Removing the payment tag drops access immediately, no session reload needed.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.UnassignTag{Tag: f.paymentTag, Post: f.paymentPost})).IsNil()
	getPost := &query.GetPostByID{PostID: f.paymentPost.ID}
	Expect(bus.Dispatch(demoTenantCtx, getPost)).IsNil()
	Expect(f.moderator.CanModeratePost(getPost.Result)).IsFalse()

	// A logistics tag stays out of reach: it is not inside the payment scope.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.AssignTag{Tag: f.logisticsTag, Post: f.logisticsPost})).IsNil()
	getLogistics := &query.GetPostByID{PostID: f.logisticsPost.ID}
	Expect(bus.Dispatch(demoTenantCtx, getLogistics)).IsNil()
	Expect(f.moderator.CanModeratePost(getLogistics.Result)).IsFalse()
}

func TestModerationScope_ChangingRoleClearsScope(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)

	// Demote the moderator back to visitor: scope rows must be removed.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.ChangeUserRole{UserID: f.moderator.ID, Role: enum.RoleVisitor})).IsNil()
	scope := &query.GetModerationScope{UserID: f.moderator.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).IsNil()

	// Re-promotion starts unscoped rather than inheriting the old payment scope.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.ChangeUserRole{UserID: f.moderator.ID, Role: enum.RoleCollaborator})).IsNil()
	scope = &query.GetModerationScope{UserID: f.moderator.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).IsNil()
}

func TestModerationScope_DeletingTagClearsScopeRows(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)

	Expect(bus.Dispatch(jonSnowCtx, &cmd.DeleteTag{Tag: f.paymentTag})).IsNil()
	scope := &query.GetModerationScope{UserID: f.moderator.ID}
	Expect(bus.Dispatch(demoTenantCtx, scope)).IsNil()
	Expect(scope.Result).HasLen(0)
}

func TestModerationScope_PendingPostsHiddenOutsideScope(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)

	// Make both posts pending and attach the loaded scope to the moderator.
	_, err := trx.Execute("UPDATE posts SET is_approved = false WHERE tenant_id = $1", demoTenant.ID)
	Expect(err).IsNil()
	f.moderator.ModerationTagIDs = []int{f.paymentTag.ID}
	f.moderator.ModerationTagSlugs = []string{f.paymentTag.Slug}
	modCtx := withUser(demoTenantCtx, f.moderator)

	// Search only returns the in-scope pending post (plus nothing else pending).
	search := &query.SearchPosts{View: "all", Limit: "all", ModerationFilter: "pending"}
	Expect(bus.Dispatch(modCtx, search)).IsNil()
	numbers := map[int]bool{}
	for _, p := range search.Result {
		numbers[p.Number] = true
	}
	Expect(numbers[f.paymentPost.Number]).IsTrue()
	Expect(numbers[f.logisticsPost.Number]).IsFalse()

	// The out-of-scope pending post cannot be opened directly either.
	getLogistics := &query.GetPostByNumber{Number: f.logisticsPost.Number}
	err = bus.Dispatch(modCtx, getLogistics)
	Expect(err).IsNotNil()

	// The in-scope pending post opens normally.
	getPayment := &query.GetPostByNumber{Number: f.paymentPost.Number}
	Expect(bus.Dispatch(modCtx, getPayment)).IsNil()
	Expect(getPayment.Result.Number).Equals(f.paymentPost.Number)

	// Approving the logistics post makes it visible again: scope only gates
	// pending content, not the public board.
	_, err = trx.Execute("UPDATE posts SET is_approved = true WHERE id = $1", f.logisticsPost.ID)
	Expect(err).IsNil()
	getLogistics = &query.GetPostByNumber{Number: f.logisticsPost.Number}
	Expect(bus.Dispatch(modCtx, getLogistics)).IsNil()
	Expect(getLogistics.Result.Number).Equals(f.logisticsPost.Number)
}

func TestModerationScope_ModerationQueueIsFiltered(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)

	// Both posts start approved; flip them to pending so they enter the queue.
	_, err := trx.Execute("UPDATE posts SET is_approved = false WHERE tenant_id = $1", demoTenant.ID)
	Expect(err).IsNil()

	// The administrator sees every pending post.
	adminItems := &query.GetModerationItems{}
	Expect(bus.Dispatch(jonSnowCtx, adminItems)).IsNil()
	Expect(len(adminItems.Result)).Equals(2)
	adminCount := &query.GetModerationCount{}
	Expect(bus.Dispatch(jonSnowCtx, adminCount)).IsNil()
	Expect(adminCount.Result).Equals(2)

	// Attach the loaded scope to the moderator and use a request context as them.
	f.moderator.ModerationTagIDs = []int{f.paymentTag.ID}
	f.moderator.ModerationTagSlugs = []string{f.paymentTag.Slug}
	modCtx := withUser(demoTenantCtx, f.moderator)

	scopedItems := &query.GetModerationItems{}
	Expect(bus.Dispatch(modCtx, scopedItems)).IsNil()
	Expect(len(scopedItems.Result)).Equals(1)
	Expect(scopedItems.Result[0].PostNumber).Equals(f.paymentPost.Number)

	scopedCount := &query.GetModerationCount{}
	Expect(bus.Dispatch(modCtx, scopedCount)).IsNil()
	Expect(scopedCount.Result).Equals(1)

	// A pending comment on the logistics post must also stay hidden.
	addComment := &cmd.AddNewComment{Post: f.logisticsPost, Content: "logistics comment pending"}
	Expect(bus.Dispatch(aryaStarkCtx, addComment)).IsNil()
	_, err = trx.Execute("UPDATE comments SET is_approved = false WHERE id = $1", addComment.Result.ID)
	Expect(err).IsNil()

	scopedItems = &query.GetModerationItems{}
	Expect(bus.Dispatch(modCtx, scopedItems)).IsNil()
	for _, item := range scopedItems.Result {
		Expect(item.Type).Equals("post")
		Expect(item.PostNumber).Equals(f.paymentPost.Number)
	}
}

// TestModerationScope_ConcurrentTagChanges verifies the permission answer
// tracks tag edits that happen concurrently. The database layer is covered by
// the tests above (assign/unassign change post.Tags live and scope rows follow
// tag deletes); here an editor goroutine mutates the in-memory post's tags
// while readers evaluate the moderator's scope against those same live tags.
// Every decision must match the tags present at evaluation time, proving no
// caching or stale state sits inside CanModeratePost.
func TestModerationScope_ConcurrentTagChanges(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := setupPaymentLogisticsFixture(t)
	moderator := &entity.User{
		Role:               enum.RoleCollaborator,
		ModerationTagIDs:   []int{f.paymentTag.ID},
		ModerationTagSlugs: []string{f.paymentTag.Slug},
	}

	// A mutable post shared by the editor and readers, guarded by its own lock.
	post := &entity.Post{ID: f.paymentPost.ID, Tags: []string{f.paymentTag.Slug}}
	var mu sync.Mutex

	var wg sync.WaitGroup
	stop := make(chan struct{})
	var wgEditors sync.WaitGroup

	// One editor keeps toggling the payment tag on the post.
	wgEditors.Add(1)
	go func() {
		defer wgEditors.Done()
		assigned := true
		for {
			select {
			case <-stop:
				return
			default:
				mu.Lock()
				if assigned {
					post.Tags = []string{}
				} else {
					post.Tags = []string{f.paymentTag.Slug}
				}
				assigned = !assigned
				mu.Unlock()
			}
		}
	}()

	violations := make(chan string, 200)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				mu.Lock()
				// Snapshot the live tags and evaluate against the snapshot so
				// the decision and the expectation use one consistent view.
				snapshot := &entity.Post{ID: post.ID, Tags: append([]string(nil), post.Tags...)}
				hasTag := len(snapshot.Tags) > 0
				got := moderator.CanModeratePost(snapshot)
				mu.Unlock()
				if got != hasTag {
					violations <- "scope decision inconsistent with live post tags"
					return
				}
			}
		}()
	}

	wg.Wait()
	close(stop)
	wgEditors.Wait()
	close(violations)
	for v := range violations {
		t.Fatal(v)
	}
}
