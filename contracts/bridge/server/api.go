package server

import (
	"io"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

type Session interface {
	Hello(claims model.BridgeClaims) (model.BridgeHello, error)
	Send(body model.SendBody) (model.SendResponse, error)
	Agents() ([]model.AgentInfo, error)
	Status(request model.StatusRequest) (model.StatusResponse, error)
}

type Clock interface {
	Now() time.Time
	Until(deadline time.Time) <-chan time.Time
}

type Options struct {
	Session         Session
	Clock           Clock
	Limit           time.Duration
	Ignored         []string
	IdentityFlagSet bool
}

type Bridge interface {
	Serve(in io.Reader, out io.Writer, notices io.Writer) error
	Deliver(delivery model.Delivery, readAt time.Time, report func(model.DeliveryReport) error)
	StreamEnded()
	Registered(id string)
}
