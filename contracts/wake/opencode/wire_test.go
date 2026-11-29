package opencode

import (
	"time"

	impl "github.com/8thlight-daveloper/landline/internal/wake/opencode"
)

func newImpl(run Run) Waker { return impl.NewWith(impl.Run(run)) }

func newDefault() Waker { return impl.New() }

var errSessionNotFound = impl.ErrSessionNotFound

const callLimit = impl.CallLimit

func newWithin(limit time.Duration) Waker { return impl.NewWithin(limit) }
