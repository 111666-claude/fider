package postgres_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/lib/pq"
)

// uid68HierarchyFixture holds the canonical two-level tree used by the acceptance
// scenarios:
//
//	Payment (root)
//	├── Invoice (child)
//	└── Refund  (child)
//
// plus a second root Billing used as the destination of the concurrent
// reparenting. Three posts carry one tag each.
type uid68HierarchyFixture struct {
	payment *entity.Tag
	invoice *entity.Tag
	refund  *entity.Tag
	billing *entity.Tag

	paymentPost *entity.Post
	invoicePost *entity.Post
	refundPost  *entity.Post
}

func uid68CreateHierarchyFixture(t *testing.T, ctx context.Context) *uid68HierarchyFixture {
	t.Helper()

	addTag := func(name string, parentID int) *entity.Tag {
		c := &cmd.AddNewTag{Name: name, Color: "123456", IsPublic: true, ParentID: parentID}
		if err := bus.Dispatch(ctx, c); err != nil {
			t.Fatalf("failed to create tag %q (parent=%d): %v", name, parentID, err)
		}
		return c.Result
	}

	f := &uid68HierarchyFixture{
		payment: addTag("H68 Payment", 0),
		billing: addTag("H68 Billing", 0),
	}
	f.invoice = addTag("H68 Invoice", f.payment.ID)
	f.refund = addTag("H68 Refund", f.payment.ID)

	addPost := func(title string) *entity.Post {
		c := &cmd.AddNewPost{Title: title, Description: "hierarchy acceptance post"}
		if err := bus.Dispatch(ctx, c); err != nil {
			t.Fatalf("failed to create post %q: %v", title, err)
		}
		return c.Result
	}

	f.paymentPost = addPost("H68 Payment issue")
	f.invoicePost = addPost("H68 Invoice issue")
	f.refundPost = addPost("H68 Refund issue")

	assign := func(tag *entity.Tag, post *entity.Post) {
		if err := bus.Dispatch(ctx, &cmd.AssignTag{Tag: tag, Post: post}); err != nil {
			t.Fatalf("failed to assign tag %d to post %d: %v", tag.ID, post.ID, err)
		}
	}
	assign(f.payment, f.paymentPost)
	assign(f.invoice, f.invoicePost)
	assign(f.refund, f.refundPost)

	return f
}

// uid68SearchPostIDs runs a View=all search (ORDER BY id DESC, a stable unique
// ordering) and returns the resulting post IDs.
func uid68SearchPostIDs(t *testing.T, ctx context.Context, slugs []string, includeChildren bool, limit string) []int {
	t.Helper()
	q := &query.SearchPosts{
		View:            "all",
		Limit:           limit,
		Tags:            slugs,
		IncludeChildren: includeChildren,
	}
	if err := bus.Dispatch(ctx, q); err != nil {
		t.Fatalf("search posts tags=%v includeChildren=%v: %v", slugs, includeChildren, err)
	}
	ids := make([]int, 0, len(q.Result))
	for _, p := range q.Result {
		ids = append(ids, p.ID)
	}
	return ids
}

func uid68ExpectIDSet(t *testing.T, got []int, want ...int) {
	t.Helper()
	gotSet := map[int]bool{}
	for _, id := range got {
		if gotSet[id] {
			t.Fatalf("duplicate post id %d in result set %v", id, got)
		}
		gotSet[id] = true
	}
	if len(gotSet) != len(want) {
		t.Fatalf("filter set size mismatch: got %v, want %v", got, want)
	}
	for _, id := range want {
		if !gotSet[id] {
			t.Fatalf("filter set %v missing expected post %d (want %v)", got, id, want)
		}
	}
}

// uid68JoinIDs renders id slices as comma-separated strings for snapshot keys.
func uid68JoinIDs(ids ...int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

// TestUID68TagHierarchy_TwoLevelFilterSets verifies the core acceptance contract on
// a two-level tree with three posts:
//   - filtering a parent without descendants keeps the original exact match;
//   - with IncludeChildren the parent filter covers the whole subtree;
//   - child filters stay exact;
//   - LIMIT pagination is applied by the query layer to the expanded set and
//     pages are stable prefixes of the id-DESC ordering;
//   - renaming and reparenting tags never loses post-tag associations;
//   - cycles, self parents, depth > 2 and cross-tenant parents are rejected.
func TestUID68TagHierarchy_TwoLevelFilterSets(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	f := uid68CreateHierarchyFixture(t, jonSnowCtx)

	// The tree is persisted with the expected parent links.
	allTags := &query.GetAllTags{}
	assert.Expect(bus.Dispatch(demoTenantCtx, allTags)).IsNil()
	bySlug := map[string]*entity.Tag{}
	for _, tag := range allTags.Result {
		bySlug[tag.Slug] = tag
	}
	assert.Expect(bySlug["h68-payment"].ParentID).Equals(0)
	assert.Expect(bySlug["h68-billing"].ParentID).Equals(0)
	assert.Expect(bySlug["h68-invoice"].ParentID).Equals(f.payment.ID)
	assert.Expect(bySlug["h68-refund"].ParentID).Equals(f.payment.ID)

	// 1. Parent filter WITHOUT descendants is the original flat behavior:
	//    only the post directly carrying the parent tag.
	exactParent := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, false, "100")
	uid68ExpectIDSet(t, exactParent, f.paymentPost.ID)
	assert.Expect(exactParent).Equals([]int{f.paymentPost.ID})

	// 2. Parent filter WITH descendants returns all three posts. View=all sorts
	//    by id DESC, and posts were created payment -> invoice -> refund, so
	//    the stable order is refund, invoice, payment.
	withChildren := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, true, "100")
	uid68ExpectIDSet(t, withChildren, f.paymentPost.ID, f.invoicePost.ID, f.refundPost.ID)
	assert.Expect(withChildren).Equals([]int{f.refundPost.ID, f.invoicePost.ID, f.paymentPost.ID})

	// 3. Child filters remain exact and a leaf has no descendants to expand.
	invoiceOnly := uid68SearchPostIDs(t, demoTenantCtx, []string{f.invoice.Slug}, true, "100")
	assert.Expect(invoiceOnly).Equals([]int{f.invoicePost.ID})
	refundOnly := uid68SearchPostIDs(t, demoTenantCtx, []string{f.refund.Slug}, false, "100")
	assert.Expect(refundOnly).Equals([]int{f.refundPost.ID})
	billingEmpty := uid68SearchPostIDs(t, demoTenantCtx, []string{f.billing.Slug}, true, "100")
	assert.Expect(billingEmpty).HasLen(0)

	// 4. Count/pagination consistency at the query layer: LIMIT 1/2 slices the
	//    expanded, stably ordered set exactly like the growing-limit "show
	//    more" model used by the UI.
	firstPage := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, true, "1")
	assert.Expect(firstPage).Equals(withChildren[:1])
	secondPage := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, true, "2")
	assert.Expect(secondPage).Equals(withChildren[:2])
	allLimit := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, true, "all")
	assert.Expect(allLimit).Equals(withChildren)

	// 5. Multiple selected tags keep the original array-overlap (OR) semantics
	//    when descendants are not requested.
	multiExact := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug, f.invoice.Slug}, false, "100")
	assert.Expect(multiExact).Equals([]int{f.invoicePost.ID, f.paymentPost.ID})

	// 6. Renaming the parent changes its slug but keeps its id and every
	//    post association (post_tags is keyed by tag id).
	renameParent := &cmd.UpdateTag{
		TagID: f.payment.ID, Name: "H68 Payments", Color: f.payment.Color,
		IsPublic: true, ParentID: 0,
	}
	assert.Expect(bus.Dispatch(jonSnowCtx, renameParent)).IsNil()
	assert.Expect(renameParent.Result.Slug).Equals("h68-payments")
	// Keep the fixture in sync with the renamed row (same id/parent link).
	f.payment = renameParent.Result

	assignedToPayment := &query.GetAssignedTags{Post: f.paymentPost}
	assert.Expect(bus.Dispatch(demoTenantCtx, assignedToPayment)).IsNil()
	assert.Expect(assignedToPayment.Result).HasLen(1)
	assert.Expect(assignedToPayment.Result[0].ID).Equals(f.payment.ID)
	assert.Expect(assignedToPayment.Result[0].Name).Equals("H68 Payments")

	renamedExact := uid68SearchPostIDs(t, demoTenantCtx, []string{renameParent.Result.Slug}, false, "100")
	assert.Expect(renamedExact).Equals([]int{f.paymentPost.ID})
	renamedChildren := uid68SearchPostIDs(t, demoTenantCtx, []string{renameParent.Result.Slug}, true, "100")
	uid68ExpectIDSet(t, renamedChildren, f.paymentPost.ID, f.invoicePost.ID, f.refundPost.ID)

	// Renaming a child likewise preserves its association and its place in
	// the expanded parent set.
	renameChild := &cmd.UpdateTag{
		TagID: f.invoice.ID, Name: "H68 Invoices", Color: f.invoice.Color,
		IsPublic: true, ParentID: f.payment.ID,
	}
	assert.Expect(bus.Dispatch(jonSnowCtx, renameChild)).IsNil()
	f.invoice = renameChild.Result
	assignedToInvoice := &query.GetAssignedTags{Post: f.invoicePost}
	assert.Expect(bus.Dispatch(demoTenantCtx, assignedToInvoice)).IsNil()
	assert.Expect(assignedToInvoice.Result[0].ID).Equals(f.invoice.ID)
	invoiceRenamed := uid68SearchPostIDs(t, demoTenantCtx, []string{renameChild.Result.Slug}, true, "100")
	assert.Expect(invoiceRenamed).Equals([]int{f.invoicePost.ID})

	// 7. Moving a child (reparent Refund from Payment to Billing) keeps the
	//    post-tag association and changes only the descendant expansion.
	moveRefund := &cmd.UpdateTag{
		TagID: f.refund.ID, Name: f.refund.Name, Color: f.refund.Color,
		IsPublic: true, ParentID: f.billing.ID,
	}
	assert.Expect(bus.Dispatch(jonSnowCtx, moveRefund)).IsNil()

	assignedToRefund := &query.GetAssignedTags{Post: f.refundPost}
	assert.Expect(bus.Dispatch(demoTenantCtx, assignedToRefund)).IsNil()
	assert.Expect(assignedToRefund.Result).HasLen(1)
	assert.Expect(assignedToRefund.Result[0].ID).Equals(f.refund.ID)

	paymentAfterMove := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, true, "100")
	assert.Expect(paymentAfterMove).Equals([]int{f.invoicePost.ID, f.paymentPost.ID})
	billingAfterMove := uid68SearchPostIDs(t, demoTenantCtx, []string{f.billing.Slug}, true, "100")
	assert.Expect(billingAfterMove).Equals([]int{f.refundPost.ID})
	// The direct (non-descendant) filter is unaffected by the move.
	paymentExactAfterMove := uid68SearchPostIDs(t, demoTenantCtx, []string{f.payment.Slug}, false, "100")
	assert.Expect(paymentExactAfterMove).Equals([]int{f.paymentPost.ID})

	// 8. Hierarchy invariants are rejected at the store layer as well as the
	//    action layer.
	invalidCases := []struct {
		name      string
		cmd       any
		wantCause error
	}{
		{
			name:      "self parent",
			cmd:       &cmd.UpdateTag{TagID: f.payment.ID, Name: f.payment.Name, Color: f.payment.Color, IsPublic: true, ParentID: f.payment.ID},
			wantCause: app.ErrInvalidTagParent,
		},
		{
			name:      "parent under its own child (cycle / depth)",
			cmd:       &cmd.UpdateTag{TagID: f.payment.ID, Name: f.payment.Name, Color: f.payment.Color, IsPublic: true, ParentID: f.invoice.ID},
			wantCause: app.ErrInvalidTagParent,
		},
		{
			name:      "child pointing at itself",
			cmd:       &cmd.UpdateTag{TagID: f.invoice.ID, Name: f.invoice.Name, Color: f.invoice.Color, IsPublic: true, ParentID: f.invoice.ID},
			wantCause: app.ErrInvalidTagParent,
		},
		{
			name:      "create under a child tag (depth > 2)",
			cmd:       &cmd.AddNewTag{Name: "H68 Grandchild", Color: "FFFFFF", IsPublic: true, ParentID: f.invoice.ID},
			wantCause: app.ErrInvalidTagParent,
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := bus.Dispatch(jonSnowCtx, tc.cmd)
			if err == nil {
				t.Fatalf("expected rejection for %s", tc.name)
			}
			if cause := errors.Cause(err); cause != tc.wantCause {
				t.Fatalf("expected cause %v, got %v (err=%v)", tc.wantCause, cause, err)
			}
		})
	}

	// 9. Cross-tenant parent is rejected: an Avengers (tenant 2) tag must
	//    not be parent of a Demo (tenant 1) tag.
	avengersTag := &cmd.AddNewTag{Name: "H68 Avengers Root", Color: "000000", IsPublic: true}
	assert.Expect(bus.Dispatch(tonyStarkCtx, avengersTag)).IsNil()

	crossCreate := &cmd.AddNewTag{Name: "H68 Cross Tenant", Color: "FFFFFF", IsPublic: true, ParentID: avengersTag.Result.ID}
	err := bus.Dispatch(jonSnowCtx, crossCreate)
	if errors.Cause(err) != app.ErrNotFound {
		t.Fatalf("expected cross-tenant create to fail with ErrNotFound, got %v", err)
	}

	crossUpdate := &cmd.UpdateTag{TagID: f.invoice.ID, Name: f.invoice.Name, Color: f.invoice.Color, IsPublic: true, ParentID: avengersTag.Result.ID}
	err = bus.Dispatch(jonSnowCtx, crossUpdate)
	if errors.Cause(err) != app.ErrNotFound {
		t.Fatalf("expected cross-tenant update to fail with ErrNotFound, got %v", err)
	}
}

// TestUID68TagHierarchy_ConcurrentReparent runs the prescribed concurrency check:
// the two-level tree and three posts are committed in the Avengers tenant on
// independent connections; while several readers repeatedly evaluate the
// parent filter (with and without descendants) and the stable id-DESC order,
// exactly one goroutine changes Refund's parent from Payment to Billing and
// commits it. Every observed result set must be a valid non-duplicate,
// stably ordered snapshot; after the change the final subtree sets are exact.
func TestUID68TagHierarchy_ConcurrentReparent(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Build the scenario in its own committed transaction so the writer and
	// readers can use separate connections (the test harness transaction is
	// rolled back at teardown and must not be shared across goroutines).
	// demoTenantCtx carries the synthetic web.Request needed by avatar/URL
	// mapping inside Post.ToModel; withUser repoints tenant/user to Tony.
	setupTrx, err := dbx.BeginTx(context.Background())
	if err != nil {
		t.Fatalf("begin setup tx: %v", err)
	}
	setupCtx := context.WithValue(withUser(demoTenantCtx, tonyStark), app.TransactionCtxKey, setupTrx)
	f := uid68CreateHierarchyFixture(t, setupCtx)
	if err := setupTrx.Commit(); err != nil {
		t.Fatalf("commit setup: %v", err)
	}

	t.Cleanup(func() {
		_, _ = dbx.Connection().Exec(`UPDATE tags SET parent_id = NULL WHERE tenant_id = $1 AND id = ANY($2)`,
			avengersTenant.ID, pq.Array([]int{f.payment.ID, f.invoice.ID, f.refund.ID, f.billing.ID}))
		_, _ = dbx.Connection().Exec(`DELETE FROM post_subscribers WHERE tenant_id = $1 AND post_id = ANY($2)`,
			avengersTenant.ID, pq.Array([]int{f.paymentPost.ID, f.invoicePost.ID, f.refundPost.ID}))
		_, _ = dbx.Connection().Exec(`DELETE FROM post_tags WHERE tenant_id = $1 AND post_id = ANY($2)`,
			avengersTenant.ID, pq.Array([]int{f.paymentPost.ID, f.invoicePost.ID, f.refundPost.ID}))
		_, _ = dbx.Connection().Exec(`DELETE FROM posts WHERE tenant_id = $1 AND id = ANY($2)`,
			avengersTenant.ID, pq.Array([]int{f.paymentPost.ID, f.invoicePost.ID, f.refundPost.ID}))
		_, _ = dbx.Connection().Exec(`DELETE FROM tags WHERE tenant_id = $1 AND id = ANY($2)`,
			avengersTenant.ID, pq.Array([]int{f.payment.ID, f.invoice.ID, f.refund.ID, f.billing.ID}))
	})

	// readIDs runs one search on a fresh short-lived transaction/connection.
	readIDs := func(slugs []string, includeChildren bool) []int {
		rtx, err := dbx.BeginTx(context.Background())
		if err != nil {
			t.Errorf("begin read tx: %v", err)
			return nil
		}
		rctx := context.WithValue(withUser(demoTenantCtx, tonyStark), app.TransactionCtxKey, rtx)
		q := &query.SearchPosts{View: "all", Limit: "100", Tags: slugs, IncludeChildren: includeChildren}
		if err := bus.Dispatch(rctx, q); err != nil {
			_ = rtx.Rollback()
			t.Errorf("concurrent search failed: %v", err)
			return nil
		}
		_ = rtx.Rollback()
		ids := make([]int, 0, len(q.Result))
		for _, p := range q.Result {
			ids = append(ids, p.ID)
		}
		return ids
	}

	validExpandedSets := map[string]bool{
		// Before the move commits: Payment -> Invoice + Refund (all three),
		// in the id-DESC order returned by View=all.
		uid68JoinIDs(f.refundPost.ID, f.invoicePost.ID, f.paymentPost.ID): true,
		// After the move commits (or the expansion snapshot sees the move):
		// Payment -> Invoice only (Payment itself is always a direct match).
		uid68JoinIDs(f.invoicePost.ID, f.paymentPost.ID): true,
	}

	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		violations []string
	)
	recordViolation := func(format string, args ...any) {
		mu.Lock()
		violations = append(violations, fmt.Sprintf(format, args...))
		mu.Unlock()
	}

	start := make(chan struct{})
	readerCount := 6
	iterations := 25
	for g := 0; g < readerCount; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < iterations; i++ {
				ids := readIDs([]string{f.payment.Slug}, true)
				if ids == nil {
					continue
				}
				key := uid68JoinIDs(ids...)
				if !validExpandedSets[key] {
					recordViolation("unexpected expanded payment set during reparent: %v", ids)
				}
				// Stable ordering: View=all is ORDER BY id DESC with unique ids.
				for j := 1; j < len(ids); j++ {
					if ids[j-1] <= ids[j] {
						recordViolation("order not stable id-DESC in %v", ids)
						break
					}
				}
				// No duplicates is already implied by the set key check, but
				// assert it explicitly as well.
				seen := map[int]bool{}
				for _, id := range ids {
					if seen[id] {
						recordViolation("duplicate post id %d in %v", id, ids)
						break
					}
					seen[id] = true
				}
				// The exact parent filter never includes children and the
				// parent tag itself is never moved, so it is always exactly
				// the payment post in stable order.
				exact := readIDs([]string{f.payment.Slug}, false)
				if len(exact) != 1 || exact[0] != f.paymentPost.ID {
					recordViolation("exact payment filter drifted during reparent: %v", exact)
				}
			}
		}()
	}

	// The single concurrent parent change: Refund moves Payment -> Billing.
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		// Give the readers a moment to be inside their query loops so the
		// update genuinely overlaps concurrent reads.
		time.Sleep(20 * time.Millisecond)

		wtx, err := dbx.BeginTx(context.Background())
		if err != nil {
			t.Errorf("begin writer tx: %v", err)
			return
		}
		wctx := context.WithValue(withUser(demoTenantCtx, tonyStark), app.TransactionCtxKey, wtx)
		move := &cmd.UpdateTag{
			TagID: f.refund.ID, Name: f.refund.Name, Color: f.refund.Color,
			IsPublic: true, ParentID: f.billing.ID,
		}
		if err := bus.Dispatch(wctx, move); err != nil {
			_ = wtx.Rollback()
			t.Errorf("concurrent reparent failed: %v", err)
			return
		}
		if err := wtx.Commit(); err != nil {
			t.Errorf("commit concurrent reparent: %v", err)
		}
	}()

	close(start)
	wg.Wait()

	mu.Lock()
	if len(violations) > 0 {
		mu.Unlock()
		t.Fatalf("concurrent filter/order violations:\n  - %s", strings.Join(violations, "\n  - "))
	}
	mu.Unlock()

	// Final state after the concurrent move is committed.
	finalPayment := readIDs([]string{f.payment.Slug}, true)
	assert.Expect(finalPayment).Equals([]int{f.invoicePost.ID, f.paymentPost.ID})

	finalBilling := readIDs([]string{f.billing.Slug}, true)
	assert.Expect(finalBilling).Equals([]int{f.refundPost.ID})

	finalRefundExact := readIDs([]string{f.refund.Slug}, false)
	assert.Expect(finalRefundExact).Equals([]int{f.refundPost.ID})

	// The post-tag association survived the concurrent parent change.
	atx, err := dbx.BeginTx(context.Background())
	if err != nil {
		t.Fatalf("begin association tx: %v", err)
	}
	actx := context.WithValue(withUser(demoTenantCtx, tonyStark), app.TransactionCtxKey, atx)
	assigned := &query.GetAssignedTags{Post: &entity.Post{ID: f.refundPost.ID}}
	if err := bus.Dispatch(actx, assigned); err != nil {
		_ = atx.Rollback()
		t.Fatalf("get assigned tags after reparent: %v", err)
	}
	_ = atx.Rollback()
	assert.Expect(assigned.Result).HasLen(1)
	assert.Expect(assigned.Result[0].ID).Equals(f.refund.ID)
	assert.Expect(assigned.Result[0].ParentID).Equals(f.billing.ID)
}
