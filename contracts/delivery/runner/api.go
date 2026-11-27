package runner

import (
	"context"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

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

type Runner interface {
	Run(ctx context.Context)
}
