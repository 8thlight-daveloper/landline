//go:build !windows

package navigatorserver

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

func start(t *testing.T, change func(*Options)) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ns")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	options := Defaults(func() []byte { return []byte(`{"status":"none"}`) })
	options.Deadline = 400 * time.Millisecond
	if change != nil {
		change(&options)
	}
	go Serve(listener, options)
	return path
}

func dial(t *testing.T, path string) net.Conn {
	t.Helper()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func readAll(conn net.Conn, within time.Duration) string {
	conn.SetReadDeadline(time.Now().Add(within))
	data, _ := io.ReadAll(conn)
	return string(data)
}

func TestASelectionRequestGetsOneLineOfReplyAndAnythingElseGetsTheUnknownRequestError(t *testing.T) {
	path := start(t, nil)
	asked := dial(t, path)
	asked.Write([]byte("selection\n"))
	if got := readAll(asked, time.Second); got != "{\"status\":\"none\"}\n" {
		t.Errorf("%q", got)
	}
	bogus := dial(t, path)
	bogus.Write([]byte("bogus\n"))
	if got := readAll(bogus, time.Second); got != unknownRequest {
		t.Errorf("%q", got)
	}
}

func TestALineOfSixtyFourBytesWithItsNewlineIsServedAndOneLongerOrWithoutANewlineGetsNothing(t *testing.T) {
	path := start(t, nil)
	exact := dial(t, path)
	exact.Write([]byte(strings.Repeat("x", 63) + "\n"))
	if got := readAll(exact, time.Second); got != unknownRequest {
		t.Errorf("64 bytes with the newline: %q", got)
	}
	long := dial(t, path)
	long.Write([]byte(strings.Repeat("x", 64) + "\n"))
	if got := readAll(long, time.Second); got != "" {
		t.Errorf("65 bytes: %q", got)
	}
	silent := dial(t, path)
	silent.Write([]byte("selection"))
	if got := readAll(silent, time.Second); got != "" {
		t.Errorf("no newline: %q", got)
	}
}

func TestAPeerThatIsNotTheCurrentUserIsDroppedWithNoBytes(t *testing.T) {
	path := start(t, func(o *Options) {
		o.PeerUID = func(net.Conn) (uint32, error) { return peeruser.Current() + 1, nil }
	})
	conn := dial(t, path)
	conn.Write([]byte("selection\n"))
	if got := readAll(conn, time.Second); got != "" {
		t.Errorf("%q", got)
	}
}

func TestAPeerWhoseUserIdCannotBeReadIsDropped(t *testing.T) {
	path := start(t, func(o *Options) {
		o.PeerUID = func(net.Conn) (uint32, error) { return 0, io.ErrUnexpectedEOF }
	})
	conn := dial(t, path)
	conn.Write([]byte("selection\n"))
	if got := readAll(conn, time.Second); got != "" {
		t.Errorf("%q", got)
	}
}

func TestTheSeventeenthConnectionIsClosedAtOnceAndASlotFreesWhenOneCloses(t *testing.T) {
	path := start(t, func(o *Options) { o.Deadline = 3 * time.Second })
	var held []net.Conn
	for range MaxConnections {
		held = append(held, dial(t, path))
	}
	extra := dial(t, path)
	extra.Write([]byte("selection\n"))
	start := time.Now()
	if got := readAll(extra, time.Second); got != "" || time.Since(start) > 500*time.Millisecond {
		t.Errorf("the extra connection got %q after %s", got, time.Since(start))
	}
	held[0].Close()
	if got := servedWithin(t, path, time.Second); !strings.HasPrefix(got, "{") {
		t.Errorf("a freed slot did not serve: %q", got)
	}
	held[15].Write([]byte("selection\n"))
	if got := readAll(held[15], time.Second); !strings.HasPrefix(got, "{") {
		t.Errorf("the sixteenth was not served: %q", got)
	}
}

func TestASilentClientHoldsOnlyItsOwnSlotForTheDeadline(t *testing.T) {
	path := start(t, nil)
	silent := dial(t, path)
	begun := time.Now()
	if got := readAll(silent, 2*time.Second); got != "" {
		t.Errorf("%q", got)
	}
	if took := time.Since(begun); took < 300*time.Millisecond || took > time.Second {
		t.Errorf("the silent connection closed after %s, not the deadline of 400ms", took)
	}
}

func servedWithin(t *testing.T, path string, within time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		conn := dial(t, path)
		conn.Write([]byte("selection\n"))
		if got := readAll(conn, 200*time.Millisecond); got != "" || !time.Now().Before(deadline) {
			return got
		}
	}
}

type flakyListener struct {
	net.Listener
	failures int
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.failures > 0 {
		l.failures--
		return nil, syscall.EMFILE
	}
	return l.Listener.Accept()
}

func TestATransientAcceptErrorDoesNotStopTheServer(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ns")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		Serve(&flakyListener{Listener: listener, failures: 2}, Defaults(func() []byte { return []byte(`{"status":"none"}`) }))
	}()
	if got := servedWithin(t, path, time.Second); got != "{\"status\":\"none\"}\n" {
		t.Errorf("%q", got)
	}
	listener.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("Serve did not return after the listener closed")
	}
}

func TestTheBackoffStartsAtFiveMillisecondsDoublesAndStopsAtOneSecond(t *testing.T) {
	var got []time.Duration
	var wait time.Duration
	for range 10 {
		wait = nextBackoff(wait)
		got = append(got, wait)
	}
	want := []time.Duration{5, 10, 20, 40, 80, 160, 320, 640, 1000, 1000}
	for i := range want {
		if got[i] != want[i]*time.Millisecond {
			t.Fatalf("%v", got)
		}
	}
}

type brokenListener struct {
	net.Listener
	calls  atomic.Int32
	closed atomic.Bool
}

func (l *brokenListener) Accept() (net.Conn, error) {
	l.calls.Add(1)
	if l.closed.Load() {
		return nil, net.ErrClosed
	}
	return nil, syscall.EMFILE
}

func TestAPermanentAcceptErrorIsRetriedWithGrowingWaitsAndServeStillReturnsOnClose(t *testing.T) {
	listener := &brokenListener{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Serve(listener, Defaults(func() []byte { return nil }))
	}()
	time.Sleep(300 * time.Millisecond)
	if calls := listener.calls.Load(); calls < 3 || calls > 10 {
		t.Errorf("%d accepts in 300 ms", calls)
	}
	listener.closed.Store(true)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("Serve did not return after the listener closed")
	}
}

type closeRecorder struct {
	net.Conn
	slots  chan struct{}
	inside int
}

func (c *closeRecorder) Close() error {
	c.inside = len(c.slots)
	return nil
}

func TestTheSlotIsFreedBeforeTheConnectionIsClosed(t *testing.T) {
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	client, server := net.Pipe()
	defer client.Close()
	conn := &closeRecorder{Conn: server, slots: slots}
	options := Options{PeerUID: func(net.Conn) (uint32, error) { return 0, syscall.EINVAL }}
	serveConn(conn, slots, options)
	if conn.inside != 0 {
		t.Errorf("%d slots held when the connection closed", conn.inside)
	}
}
