package webhook_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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
	"github.com/getfider/fider/app/pkg/env"
	pkgwebhook "github.com/getfider/fider/app/pkg/webhook"
	"github.com/getfider/fider/app/services/httpclient"
	"github.com/getfider/fider/app/services/sqlstore/postgres"
	"github.com/getfider/fider/app/services/webhook"
)

// fakeReceiver returns, in order: a request that times out, then a 500, then a
// 200. Every later request also returns 200. It records how many HTTP requests
// it actually received.
type fakeReceiver struct {
	hits    int32
	timeout time.Duration
	server  *httptest.Server
}

func newFakeReceiver(t *testing.T, timeout time.Duration) *fakeReceiver {
	t.Helper()
	f := &fakeReceiver{timeout: timeout}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(atomic.AddInt32(&f.hits, 1))
		switch n {
		case 1:
			// Simulate a slow receiver that exceeds the client deadline.
			time.Sleep(timeout)
			w.WriteHeader(http.StatusOK)
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("internal error"))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeReceiver) hitsCount() int {
	return int(atomic.LoadInt32(&f.hits))
}

func setupIntegration(t *testing.T) context.Context {
	t.Helper()
	RegisterT(t)

	// Real SQL store + real HTTP client + the webhook service under test.
	bus.Init(postgres.Service{}, httpclient.Service{}, webhook.Service{})

	// Local httptest receiver would otherwise be blocked by the SSRF guard.
	originalAllowPrivate := env.Config.AllowPrivateNetworkTargets
	originalMaxAttempts := env.Config.Webhook.MaxAttempts
	originalRetryInterval := env.Config.Webhook.RetryInterval
	originalMaxRetry := env.Config.Webhook.MaxRetryInterval
	originalHistory := env.Config.Webhook.DeliveryHistoryLimit
	originalDisableOnFailure := env.Config.Webhook.DisableOnFailure
	t.Cleanup(func() {
		env.Config.AllowPrivateNetworkTargets = originalAllowPrivate
		env.Config.Webhook.MaxAttempts = originalMaxAttempts
		env.Config.Webhook.RetryInterval = originalRetryInterval
		env.Config.Webhook.MaxRetryInterval = originalMaxRetry
		env.Config.Webhook.DeliveryHistoryLimit = originalHistory
		env.Config.Webhook.DisableOnFailure = originalDisableOnFailure
	})
	env.Config.AllowPrivateNetworkTargets = true
	env.Config.Webhook.MaxAttempts = 5
	env.Config.Webhook.RetryInterval = 50 * time.Millisecond
	env.Config.Webhook.MaxRetryInterval = 200 * time.Millisecond
	env.Config.Webhook.DeliveryHistoryLimit = 100
	// Keep the subscription enabled throughout the retry test.
	env.Config.Webhook.DisableOnFailure = false

	return context.Background()
}

// tenantContext opens a fresh transaction-scoped context for the given tenant.
func tenantContext(parent context.Context, tenantID int) (context.Context, *dbx.Trx) {
	trx, err := dbx.BeginTx(parent)
	Expect(err).IsNil()
	ctx := context.WithValue(parent, app.TenantCtxKey, &entity.Tenant{ID: tenantID})
	ctx = context.WithValue(ctx, app.TransactionCtxKey, trx)
	return ctx, trx
}

func createTestWebhook(t *testing.T, parent context.Context, tenantID int, url string) *entity.Webhook {
	t.Helper()
	ctx, trx := tenantContext(parent, tenantID)
	defer trx.MustCommit()

	create := &query.CreateEditWebhook{
		Name:        "Integration hook",
		Type:        enum.WebhookNewPost,
		Status:      enum.WebhookEnabled,
		Url:         url,
		Content:     `{"hello":"world"}`,
		HttpMethod:  http.MethodPost,
		HttpHeaders: entity.HttpHeaders{"Authorization": "Bearer secret-token", "X-Trace": "abc"},
	}
	Expect(bus.Dispatch(ctx, create)).IsNil()

	get := &query.GetWebhook{ID: create.Result}
	Expect(bus.Dispatch(ctx, get)).IsNil()

	t.Cleanup(func() {
		c, tx := tenantContext(context.Background(), tenantID)
		_, _ = tx.Execute("DELETE FROM webhook_deliveries WHERE webhook_id = $1", create.Result)
		_, _ = tx.Execute("DELETE FROM webhooks WHERE id = $1", create.Result)
		tx.MustCommit()
		_ = c
	})
	return get.Result
}

func waitUntil(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for condition: %s", message)
}

func getDelivery(parent context.Context, tenantID, webhookID, deliveryID int) *entity.WebhookDelivery {
	ctx, trx := tenantContext(parent, tenantID)
	defer trx.MustCommit()
	q := &query.GetWebhookDeliveryByID{WebhookID: webhookID, ID: deliveryID}
	if err := bus.Dispatch(ctx, q); err != nil {
		return nil
	}
	return q.Result
}

// countViaPool runs a read in autocommit mode (no pre-begun transaction), so it
// always observes the latest committed state. A transaction begun before another
// connection commits would otherwise hold a stale snapshot under the test
// database's isolation level.
func countViaPool(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	Expect(dbx.Connection().QueryRow(query, args...).Scan(&n)).IsNil()
	return n
}

// End-to-end: a business event whose receiver first times out, then returns 500,
// then 200 is eventually delivered exactly once successfully. The worker is
// restarted between two processing cycles; delivery counts and final state are
// asserted.
func TestWebhookDelivery_RetryAcrossWorkerRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test uses a real HTTP server and database")
	}

	// A short client timeout so the first (slow) response fails fast. With
	// AllowPrivateNetworkTargets=true the httpclient uses http.DefaultClient.
	originalClient := http.DefaultClient
	http.DefaultClient = &http.Client{Timeout: 150 * time.Millisecond}
	t.Cleanup(func() { http.DefaultClient = originalClient })

	const tenantID = 1
	parent := setupIntegration(t)
	receiver := newFakeReceiver(t, 400*time.Millisecond)
	wh := createTestWebhook(t, parent, tenantID, receiver.server.URL)

	// 1. Trigger the business event and commit it, so the scheduler (which runs
	//    in its own transactions) can see the pending delivery.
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
	Expect(delivery.Status).Equals(enum.DeliveryPending)
	Expect(delivery.Attempts).Equals(1)
	Expect(delivery.LastStatusCode).Equals(0) // transport failure, no HTTP status
	Expect(delivery.EventID).ContainsSubstring("evt_")

	// 2. Start a scheduler + worker and let the retry machinery run. The second
	//    HTTP attempt receives a 500, the third a 200.
	scheduler, schedulerWorker := startSchedulerWithWorker(t)

	waitUntil(t, 10*time.Second, func() bool {
		d := getDelivery(parent, tenantID, wh.ID, delivery.ID)
		return d != nil && d.Status == enum.DeliverySuccess
	}, "delivery to succeed after retries")

	// 3. Restart the worker (stop and start a fresh one) before the final
	//    verification, proving retry state is durable and not held in memory.
	scheduler.Stop()
	schedulerWorker.shutdown()

	scheduler2, worker2 := startSchedulerWithWorker(t)
	t.Cleanup(func() {
		scheduler2.Stop()
		worker2.shutdown()
	})

	final := getDelivery(parent, tenantID, wh.ID, delivery.ID)
	Expect(final).IsNotNil()
	Expect(final.Status).Equals(enum.DeliverySuccess)
	Expect(final.Attempts).Equals(3) // timeout, 500, 200
	Expect(final.LastStatusCode).Equals(http.StatusOK)
	Expect(final.NextAttemptTime()).IsNil()

	// Give any stray retry a moment, then assert the receiver was hit exactly
	// three times: one event, three attempts — never a duplicate business event.
	time.Sleep(200 * time.Millisecond)
	Expect(receiver.hitsCount()).Equals(3)
}
