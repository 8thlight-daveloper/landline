package runner

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const (
	maxAttempt    = 5
	healthyStream = 5 * time.Second
	maxDelay      = 30 * time.Second
)

var errAlreadyReported = errors.New("the delivery was already reported")

type Switchboard interface {
	Deliveries(ctx context.Context, handle func(model.Delivery)) error
	Report(id string, report model.DeliveryReport) error
}

type Handler func(delivery model.Delivery, readAt time.Time, report func(model.DeliveryReport) error)

type Options struct {
	Switchboard Switchboard
	Handle      Handler
	Gone        func(error) bool
	Backoff     func(attempt int) time.Duration
	Sleep       func(time.Duration)
	Now         func() time.Time
	Notify      func(string)
	StreamEnded func()
}

type Runner struct{ options Options }

func New(options Options) *Runner {
	if options.Backoff == nil {
		options.Backoff = defaultBackoff
	}
	if options.Sleep == nil {
		options.Sleep = time.Sleep
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Runner{options: options}
}

func defaultBackoff(attempt int) time.Duration {
	if attempt >= maxAttempt {
		return maxDelay
	}
	return min(time.Second<<attempt, maxDelay)
}

func (r *Runner) Run(ctx context.Context) {
	attempt := 0
	for ctx.Err() == nil {
		opened := r.options.Now()
		var delivered atomic.Bool
		err := r.options.Switchboard.Deliveries(ctx, func(delivery model.Delivery) {
			delivered.Store(true)
			r.options.Handle(delivery, r.options.Now(), r.reporter(delivery.ID))
		})
		if ctx.Err() != nil {
			return
		}
		if r.options.StreamEnded != nil {
			r.options.StreamEnded()
		}
		if err != nil && r.options.Notify != nil {
			r.options.Notify("landline: the delivery stream failed: " + err.Error())
		}
		if delivered.Load() || r.options.Now().Sub(opened) >= healthyStream {
			attempt = 0
		}
		r.options.Sleep(r.options.Backoff(attempt))
		attempt = min(attempt+1, maxAttempt)
	}
}

func (r *Runner) reporter(id string) func(model.DeliveryReport) error {
	var used atomic.Bool
	return func(report model.DeliveryReport) error {
		if !used.CompareAndSwap(false, true) {
			return errAlreadyReported
		}
		err := r.options.Switchboard.Report(id, report)
		if err != nil && r.options.Gone != nil && r.options.Gone(err) {
			return fmt.Errorf("%w: %w", model.ErrDeliveryGone, err)
		}
		return err
	}
}
