package webhook

import (
	"context"
	"sync"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/env"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/pkg/worker"
)

// RetryScheduler periodically claims due, pending webhook deliveries and
// enqueues one worker task per claimed delivery. All retry state lives in the
// database (status, attempts, next_attempt_at), so stopping and restarting the
// scheduler/worker loses nothing: the next tick re-claims anything that is
// still due.
type RetryScheduler struct {
	worker worker.Worker

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// NewRetryScheduler creates a scheduler bound to the given background worker.
func NewRetryScheduler(w worker.Worker) *RetryScheduler {
	return &RetryScheduler{
		worker: w,
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
}

// Start launches the scheduler loop. The tick interval is derived from
// WEBHOOK_RETRY_INTERVAL so tests can shorten it.
func (s *RetryScheduler) Start(ctx context.Context) {
	interval := env.Config.Webhook.RetryInterval
	if interval <= 0 {
		interval = time.Minute
	}
	// Wake up slightly more often than the smallest backoff so due deliveries
	// are picked up promptly, but never more often than every second.
	tick := interval / 2
	if tick < time.Second {
		tick = time.Second
	}

	log.Infof(ctx, "Webhook retry scheduler started (tick @{Interval})", dto.Props{"Interval": tick.String()})

	go func() {
		defer close(s.doneCh)

		ticker := time.NewTicker(tick)
		defer ticker.Stop()

		// Run one pass shortly after startup so pending rows created while the
		// process was down are not kept waiting for a full tick.
		initial := time.NewTimer(200 * time.Millisecond)
		defer initial.Stop()

		for {
			select {
			case <-s.stopCh:
				log.Info(ctx, "Webhook retry scheduler stopped")
				return
			case <-initial.C:
				s.tick(ctx)
			case <-ticker.C:
				s.tick(ctx)
			}
		}
	}()
}

// Stop signals the loop to exit and waits for it. Safe to call multiple times.
func (s *RetryScheduler) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	<-s.doneCh
}

func (s *RetryScheduler) tick(parent context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Errorf(parent, "Webhook retry scheduler tick panicked: @{Panic:red}", dto.Props{"Panic": r})
		}
	}()

	// The scheduler runs outside of any request, so open and commit the claim
	// transaction explicitly (mirroring the cron jobs infrastructure).
	trx, err := dbx.BeginTx(parent)
	if err != nil {
		log.Errorf(parent, "Webhook retry scheduler could not start a transaction: @{Error:red}", dto.Props{"Error": err.Error()})
		return
	}

	claimCtx := context.WithValue(parent, app.TransactionCtxKey, trx)
	claim := &cmd.RetryDueWebhookDeliveries{}
	if err = bus.Dispatch(claimCtx, claim); err != nil {
		trx.MustRollback()
		log.Errorf(parent, "Webhook retry scheduler could not claim due deliveries: @{Error:red}", dto.Props{"Error": err.Error()})
		return
	}
	if err = trx.Commit(); err != nil {
		log.Errorf(parent, "Webhook retry scheduler failed to commit claims: @{Error:red}", dto.Props{"Error": err.Error()})
		return
	}

	if len(claim.Result) == 0 {
		return
	}

	log.Infof(parent, "Webhook retry scheduler claimed @{Count} due deliveries", dto.Props{"Count": len(claim.Result)})
	for _, delivery := range claim.Result {
		// Enqueueing cannot block beyond the worker queue capacity; each claim
		// is already bounded by SchedulerBatchSize.
		s.worker.Enqueue(deliverWebhookTask(delivery))
	}
}
