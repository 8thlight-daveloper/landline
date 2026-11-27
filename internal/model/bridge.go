package model

import "errors"

type BridgeClaims struct {
	Harness        string
	Session        string
	Folder         string
	HarnessVersion string
	Model          string
	Effort         string
	Project        string
}

type BridgeHello struct {
	ID           string
	Project      string
	ProjectPeers int
}

type SessionFailure int

const (
	SessionRefused SessionFailure = iota + 1
	SessionUnreachable
	SessionMachineProblem
)

type SessionError struct {
	Failure SessionFailure
	Text    string
}

func (e *SessionError) Error() string { return e.Text }

var ErrDeliveryGone = errors.New("the switchboard holds no delivery with that id")
