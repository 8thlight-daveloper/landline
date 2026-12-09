//go:build !windows

package selectionquery

import (
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/instance"
	"github.com/8thlight-daveloper/landline/tui/internal/navigatorfiles"
	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

const (
	Budget     = 2 * time.Second
	RetryDelay = 100 * time.Millisecond

	request = "selection\n"
)

type Request struct {
	Instance    string
	Paths       instance.Paths
	SocketLimit int
	JSON        bool
}

type Environment struct {
	Now     func() time.Time
	Sleep   func(time.Duration)
	Dial    func(path string, deadline time.Time) (net.Conn, error)
	PeerUID peeruser.Reader
	UID     uint32
}

func RealEnvironment() Environment {
	return Environment{Now: time.Now, Sleep: time.Sleep, Dial: dial, PeerUID: peeruser.Read, UID: peeruser.Current()}
}

func dial(path string, deadline time.Time) (net.Conn, error) {
	dialer := net.Dialer{Deadline: deadline}
	return dialer.Dial("unix", path)
}

func Run(query Request, env Environment) Outcome {
	deadline := env.Now().Add(Budget)
	if err := instance.CheckSocketLength(query.Paths.Socket, query.SocketLimit); err != nil {
		return failure("%v", err)
	}
	if outcome, stop := checkFiles(query.Paths, env.UID); stop {
		return outcome
	}
	conn, outcome, stop := connect(query.Paths.Socket, deadline, env)
	if stop {
		return outcome
	}
	defer conn.Close()
	if uid, err := env.PeerUID(conn); err != nil || uid != env.UID {
		return failure("the process on the navigator socket is not run by the current user")
	}
	data, outcome, stop := exchange(conn, deadline)
	if stop {
		return outcome
	}
	return Interpret(data, query.Instance, query.JSON)
}

func noNavigator() Outcome {
	return Outcome{Exit: ExitNoNavigator, Reason: "landline: no navigator is running for this instance"}
}

func checkFiles(paths instance.Paths, uid uint32) (Outcome, bool) {
	for _, check := range []func() error{
		func() error { return navigatorfiles.CheckFolder(paths.Folder, uid) },
		func() error { return navigatorfiles.CheckSocket(paths.Socket, uid) },
	} {
		switch err := check(); {
		case err == nil:
		case errors.Is(err, os.ErrNotExist):
			return noNavigator(), true
		default:
			return failure("%v", err), true
		}
	}
	return Outcome{}, false
}

func connect(path string, deadline time.Time, env Environment) (net.Conn, Outcome, bool) {
	for attempt := 0; ; attempt++ {
		conn, err := env.Dial(path, deadline)
		switch {
		case err == nil:
			return conn, Outcome{}, false
		case errors.Is(err, os.ErrNotExist):
			return nil, noNavigator(), true
		case timedOut(err):
			return nil, timeout(), true
		case !busy(err):
			return nil, failure("cannot connect to the navigator: %v", err), true
		case attempt > 0 || env.Now().Add(RetryDelay).After(deadline):
			return nil, noNavigator(), true
		}
		env.Sleep(RetryDelay)
	}
}

func busy(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EAGAIN)
}

func timedOut(err error) bool {
	var network net.Error
	return !busy(err) && (errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &network) && network.Timeout()))
}

func timeout() Outcome {
	return failure("the navigator did not answer within %d seconds: timed out", int(Budget/time.Second))
}

func exchange(conn net.Conn, deadline time.Time) ([]byte, Outcome, bool) {
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, failure("%v", err), true
	}
	if _, err := io.WriteString(conn, request); err != nil {
		return nil, writeFailure(err), true
	}
	data, err := io.ReadAll(io.LimitReader(conn, MaxReply+1))
	if timedOut(err) {
		return nil, timeout(), true
	}
	if err != nil && len(data) == 0 {
		return nil, failure("the navigator closed the connection with no reply"), true
	}
	return data, Outcome{}, false
}

func writeFailure(err error) Outcome {
	if timedOut(err) {
		return timeout()
	}
	return failure("the navigator closed the connection with no reply")
}
