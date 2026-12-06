package webhook_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/env"
	pkgwebhook "github.com/getfider/fider/app/pkg/webhook"
)

type countingReceiver struct {
	hits   int32
	server *httptest.Server
}

func newCountingReceiver(t *testing.T, status int) *countingReceiver {
	t.Helper()
	r := &countingReceiver{}
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&r.hits, 1)
		w.WriteHeader(status)
	}))
	t.Cleanup(r.server.Close)
	return r
}

func (r *countingReceiver) count() int { return int(atomic.LoadInt32(&r.hits)) }

// A manual replay resends the stored snapshot: it must reuse the same event ID,
// never insert a new delivery row and never create a new business event.
func TestWebhookDelivery_ReplayReusesEvent(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test uses a real HTTP server and database")
	}

	const tenantID = 1
	parent := setupIntegration(t)

	// Receiver fails every request until we flip it to 200.
	var fail int32 = 1
	receiver := &countingReceiver{}
	receiver.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&receiver.hits, 1)
		if atomic.LoadInt32(&fail) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(receiver.server.Close)

	wh := createTestWebhook(t, parent, tenantID, receiver.server.URL)

	triggerCtx, triggerTrx := tenantContext(parent, tenantID)
	Expect(bus.Dispatch(triggerCtx, &cmd.TriggerWebhooks{
		Type:  enum.WebhookNewPost,
		Props: pkgwebhook.Props{},
	})).IsNil()
	triggerTrx.MustCommit()

	listCtx, listTrx := tenantContext(parent, tenantID)
	list := &query.ListWebhookDeliveries{WebhookID: wh.ID}
	Expect(bus.Dispatch(listCtx, list)).IsNil()
	listTrx.MustCommit()
	Expect(list.Result).HasLen(1)
	delivery := list.Result[0]
	originalEventID := delivery.EventID

	// Flip the receiver to success and replay the single stored event.
	atomic.StoreInt32(&fail, 0)
	replayCtx, replayTrx := tenantContext(parent, tenantID)
	replay := &cmd.ReplayWebhookDelivery{WebhookID: wh.ID, DeliveryID: delivery.ID}
	Expect(bus.Dispatch(replayCtx, replay)).IsNil()
	replayTrx.MustCommit()

	Expect(replay.Result.EventID).Equals(originalEventID)
	Expect(replay.Result.Status).Equals(enum.DeliverySuccess)

	// Still exactly one delivery row: replay did not create a business event.
	list2Ctx, list2Trx := tenantContext(parent, tenantID)
	list2 := &query.ListWebhookDeliveries{WebhookID: wh.ID}
	Expect(bus.Dispatch(list2Ctx, list2)).IsNil()
	list2Trx.MustCommit()
	Expect(list2.Result).HasLen(1)
	Expect(list2.Result[0].EventID).Equals(originalEventID)
}

// Disabling a subscription cancels its pending deliveries and the scheduler
// must never send them afterwards.
func TestWebhookDelivery_DisabledStopsDelivery(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test uses a real HTTP server and database")
	}

	const tenantID = 1
	parent := setupIntegration(t)
	receiver := newCountingReceiver(t, http.StatusInternalServerError)
	wh := createTestWebhook(t, parent, tenantID, receiver.server.URL)

	triggerCtx, triggerTrx := tenantContext(parent, tenantID)
	Expect(bus.Dispatch(triggerCtx, &cmd.TriggerWebhooks{
		Type:  enum.WebhookNewPost,
		Props: pkgwebhook.Props{},
	})).IsNil()
	triggerTrx.MustCommit()
	Expect(receiver.count()).Equals(1) // initial attempt only

	// Disable the subscription: its pending delivery must be cancelled.
	disableCtx, disableTrx := tenantContext(parent, tenantID)
	disable := &query.CreateEditWebhook{
		ID: wh.ID, Name: wh.Name, Type: wh.Type, Status: enum.WebhookDisabled,
		Url: wh.Url, Content: wh.Content, HttpMethod: wh.HttpMethod, HttpHeaders: wh.HttpHeaders,
	}
	Expect(bus.Dispatch(disableCtx, disable)).IsNil()
	disableTrx.MustCommit()

	// Run a scheduler+worker long enough that any retry would have fired.
	scheduler, w := startSchedulerWithWorker(t)
	time.Sleep(400 * time.Millisecond)
	scheduler.Stop()
	w.shutdown()

	Expect(receiver.count()).Equals(1) // no extra delivery happened

	checkCtx, checkTrx := tenantContext(parent, tenantID)
	list := &query.ListWebhookDeliveries{WebhookID: wh.ID}
	Expect(bus.Dispatch(checkCtx, list)).IsNil()
	checkTrx.MustCommit()
	Expect(list.Result).HasLen(1)
	Expect(list.Result[0].Status).Equals(enum.DeliveryCancelled)
}

// Deleting a subscription removes its deliveries via ON DELETE CASCADE, so no
// delivery can ever be attempted for a subscription that no longer exists.
func TestWebhookDelivery_DeletedStopsDelivery(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test uses a real HTTP server and database")
	}

	const tenantID = 1
	parent := setupIntegration(t)
	receiver := newCountingReceiver(t, http.StatusInternalServerError)
	wh := createTestWebhook(t, parent, tenantID, receiver.server.URL)

	triggerCtx, triggerTrx := tenantContext(parent, tenantID)
	Expect(bus.Dispatch(triggerCtx, &cmd.TriggerWebhooks{
		Type:  enum.WebhookNewPost,
		Props: pkgwebhook.Props{},
	})).IsNil()
	triggerTrx.MustCommit()

	deleteCtx, deleteTrx := tenantContext(parent, tenantID)
	Expect(bus.Dispatch(deleteCtx, &query.DeleteWebhook{ID: wh.ID})).IsNil()
	deleteTrx.MustCommit()

	// ON DELETE CASCADE must remove the deliveries so no delivery can ever be
	// attempted for a subscription that no longer exists. Read via autocommit
	// to observe the freshly committed delete (a pre-begun transaction would
	// hold a stale snapshot).
	n := countViaPool(t, "SELECT COUNT(*) FROM webhook_deliveries WHERE webhook_id = $1", wh.ID)
	Expect(n).Equals(0)

	// Running the scheduler must not enqueue anything for the deleted subscription.
	scheduler, w := startSchedulerWithWorker(t)
	time.Sleep(300 * time.Millisecond)
	scheduler.Stop()
	w.shutdown()

	Expect(receiver.count()).Equals(1) // only the original attempt
}

// The delivery history is bounded per subscription: oldest rows are pruned.
func TestWebhookDelivery_BoundedHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test uses a database")
	}

	const tenantID = 1
	parent := setupIntegration(t)
	env.Config.Webhook.DeliveryHistoryLimit = 3

	receiver := newCountingReceiver(t, http.StatusOK)
	wh := createTestWebhook(t, parent, tenantID, receiver.server.URL)

	for i := 0; i < 5; i++ {
		ctx, trx := tenantContext(parent, tenantID)
		Expect(bus.Dispatch(ctx, &cmd.TriggerWebhooks{
			Type:  enum.WebhookNewPost,
			Props: pkgwebhook.Props{},
		})).IsNil()
		trx.MustCommit()
	}

	listCtx, listTrx := tenantContext(parent, tenantID)
	list := &query.ListWebhookDeliveries{WebhookID: wh.ID}
	Expect(bus.Dispatch(listCtx, list)).IsNil()
	listTrx.MustCommit()
	Expect(list.Result).HasLen(3)
	// Newest rows are retained.
	Expect(list.Result[0].Attempts).Equals(1)
	Expect(list.Result[0].Status).Equals(enum.DeliverySuccess)
}
