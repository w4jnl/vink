package engine

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/w4jnl/vink/internal/domain"
)

// Sender is the outbox side of the service layer.
type Sender interface {
	// DueChannels lists the channels with a row due at or before now.
	DueChannels(ctx context.Context, now time.Time) ([]string, error)
	// DueDeliveries lists a channel's due rows, without those that wait
	// for an earlier row of the same monitor.
	DueDeliveries(ctx context.Context, channelID string, now time.Time, limit int) ([]domain.Delivery, error)
	Deliver(ctx context.Context, d domain.Delivery) error
	MarkDelivered(ctx context.Context, id string, attempt int, now time.Time) error
	RescheduleDelivery(ctx context.Context, id string, attempt int, next time.Time, errMsg string) error
	FailDelivery(ctx context.Context, id string, attempt int, now time.Time, errMsg string) error
	DropDelivery(ctx context.Context, id string) error
	EnqueueRepeats(ctx context.Context, now time.Time) (int, error)
}

// Backoff is the delay after each failed attempt; the sixth failure is
// final.
var Backoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// Dispatcher drains the deliveries outbox. Each channel is drained on its
// own, one row at a time, so a channel that does not answer holds up
// nobody else's alerts.
type Dispatcher struct {
	sender      Sender
	log         *slog.Logger
	now         func() time.Time
	Interval    time.Duration
	SendTimeout time.Duration
	MaxAttempts int
	// Batch is how many rows of a channel one turn loads.
	Batch int

	sem  chan struct{}
	wg   sync.WaitGroup
	mu   sync.Mutex
	busy map[string]bool
}

// dispatchWorkers bounds how many channels are sent to at once.
const dispatchWorkers = 16

// NewDispatcher wires a dispatcher with the design document's defaults.
func NewDispatcher(sender Sender, log *slog.Logger, now func() time.Time) *Dispatcher {
	if now == nil {
		now = time.Now
	}
	return &Dispatcher{
		sender: sender, log: log, now: now, Interval: time.Second, SendTimeout: 10 * time.Second, MaxAttempts: domain.DeliveryAttempts, Batch: 50,
		sem: make(chan struct{}, dispatchWorkers), busy: map[string]bool{},
	}
}

// RunOnce enqueues due repeats, processes every due delivery once and
// waits for the sends. Tests use it; Run does not wait.
func (d *Dispatcher) RunOnce(ctx context.Context) (sent, failed int, err error) {
	var mu sync.Mutex
	err = d.pass(ctx, func(s, f int) {
		mu.Lock()
		defer mu.Unlock()
		sent += s
		failed += f
	})
	d.wg.Wait()
	return sent, failed, err
}

// pass enqueues due repeats and starts a turn for every channel with due
// rows that is not still in its last one.
func (d *Dispatcher) pass(ctx context.Context, done func(sent, failed int)) error {
	now := d.now()
	if n, err := d.sender.EnqueueRepeats(ctx, now); err != nil {
		d.log.Error("enqueue repeats", "err", err)
	} else if n > 0 {
		d.log.Debug("repeat notifications enqueued", "n", n)
	}
	channels, err := d.sender.DueChannels(ctx, now)
	if err != nil {
		return err
	}
	for _, id := range channels {
		if !d.claim(id) {
			continue
		}
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			defer d.release(id)
			select {
			case d.sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-d.sem }()
			done(d.drain(ctx, id))
		}()
	}
	return nil
}

func (d *Dispatcher) claim(channelID string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy[channelID] {
		return false
	}
	d.busy[channelID] = true
	return true
}

func (d *Dispatcher) release(channelID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.busy, channelID)
}

// drain sends a channel's due rows in order. A send that times out ends
// the turn: the rest would only wait as long, and others need the worker.
func (d *Dispatcher) drain(ctx context.Context, channelID string) (sent, failed int) {
	due, err := d.sender.DueDeliveries(ctx, channelID, d.now(), d.Batch)
	if err != nil {
		if ctx.Err() == nil {
			d.log.Error("list due deliveries", "channel_id", channelID, "err", err)
		}
		return 0, 0
	}
	// what was sent is recorded also when the server is stopping, or the
	// next start would send it again
	record := context.WithoutCancel(ctx)
	for _, dl := range due {
		attempt := dl.Attempt + 1
		sendCtx, cancel := context.WithTimeout(ctx, d.SendTimeout)
		sendErr := d.sender.Deliver(sendCtx, dl)
		timedOut := errors.Is(sendCtx.Err(), context.DeadlineExceeded)
		cancel()
		if sendErr != nil && ctx.Err() != nil {
			return sent, failed // stopping: the attempt does not count
		}
		now := d.now()
		switch {
		case sendErr == nil:
			if err := d.sender.MarkDelivered(record, dl.ID, attempt, now); err != nil {
				d.log.Error("mark delivered", "id", dl.ID, "err", err)
			}
			sent++
		case errors.Is(sendErr, domain.ErrChannelOff):
			d.log.Info("delivery dropped", "id", dl.ID, "kind", dl.Kind, "reason", sendErr)
			if err := d.sender.DropDelivery(record, dl.ID); err != nil {
				d.log.Error("drop delivery", "id", dl.ID, "err", err)
			}
		case attempt >= d.MaxAttempts:
			d.log.Error("delivery failed for good", "id", dl.ID, "kind", dl.Kind, "attempt", attempt, "err", sendErr)
			if err := d.sender.FailDelivery(record, dl.ID, attempt, now, sendErr.Error()); err != nil {
				d.log.Error("mark failed", "id", dl.ID, "err", err)
			}
			failed++
		default:
			wait := Backoff[min(attempt-1, len(Backoff)-1)]
			d.log.Warn("delivery attempt failed", "id", dl.ID, "kind", dl.Kind, "attempt", attempt, "retry_in", wait.String(), "err", sendErr)
			if err := d.sender.RescheduleDelivery(record, dl.ID, attempt, now.Add(wait), sendErr.Error()); err != nil {
				d.log.Error("reschedule", "id", dl.ID, "err", err)
			}
		}
		if sendErr != nil && timedOut {
			return sent, failed
		}
	}
	return sent, failed
}

// Run polls until ctx is done, then waits for the sends in flight.
func (d *Dispatcher) Run(ctx context.Context) error {
	defer d.wg.Wait()
	t := time.NewTicker(d.Interval)
	defer t.Stop()
	for {
		if err := d.pass(ctx, func(int, int) {}); err != nil && ctx.Err() == nil {
			d.log.Error("dispatcher pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
