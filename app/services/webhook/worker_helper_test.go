package webhook_test

import (
	"context"
	"testing"
	"time"

	"github.com/getfider/fider/app/middlewares"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/pkg/rand"
	"github.com/getfider/fider/app/pkg/worker"
	"github.com/getfider/fider/app/services/webhook"
)

// testWorker is a real BackgroundWorker wrapped with the production
// WorkerSetup middleware (per-task database transaction), so worker tasks run
// exactly as they do in the running application.
type testWorker struct {
	worker *worker.BackgroundWorker
	done   chan struct{}
}

func startSchedulerWithWorker(t *testing.T) (*webhook.RetryScheduler, *testWorker) {
	t.Helper()

	bg := worker.New()
	bg.Use(middlewares.WorkerSetup())

	tw := &testWorker{worker: bg, done: make(chan struct{})}
	go func() {
		defer close(tw.done)
		bg.Run("test-worker")
	}()

	ctx := log.WithProperties(context.Background(), dto.Props{
		log.PropertyKeyContextID: rand.String(32),
		log.PropertyKeyTag:       "TEST-SCHED",
	})
	scheduler := webhook.NewRetryScheduler(bg)
	scheduler.Start(ctx)
	return scheduler, tw
}

// shutdown drains queued tasks and stops the Run loop.
func (w *testWorker) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = w.worker.Shutdown(ctx)
	w.worker.Stop()
	<-w.done
}
