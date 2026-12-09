//go:build !windows

package selectionquery

import (
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/instance"
	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

type clock struct {
	at     time.Time
	slept  []time.Duration
	dialed int
}

func (c *clock) now() time.Time        { return c.at }
func (c *clock) sleep(d time.Duration) { c.slept = append(c.slept, d); c.at = c.at.Add(d) }

type rig struct {
	t     *testing.T
	home  string
	paths instance.Paths
	clock *clock
	env   Environment
}

func newRig(t *testing.T) *rig {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "sq")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	paths := instance.PathsFor(home, "rex-1")
	if err := os.MkdirAll(paths.Folder, 0o700); err != nil {
		t.Fatal(err)
	}
	clk := &clock{at: time.Now()}
	env := Environment{Now: clk.now, Sleep: clk.sleep, PeerUID: peeruser.Read, UID: peeruser.Current()}
	return &rig{t: t, home: home, paths: paths, clock: clk, env: env}
}

func (r *rig) listen() *net.UnixListener {
	r.t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: r.paths.Socket, Net: "unix"})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { listener.Close() })
	return listener
}

func (r *rig) stale() {
	r.t.Helper()
	listener := r.listen()
	listener.SetUnlinkOnClose(false)
	listener.Close()
}

func (r *rig) run() Outcome {
	return Run(Request{Instance: "rex-1", Paths: r.paths, SocketLimit: 107}, r.env)
}

func (r *rig) dialWith(errs ...error) *int {
	count := 0
	r.env.Dial = func(string, time.Time) (net.Conn, error) {
		count++
		return nil, errs[min(count-1, len(errs)-1)]
	}
	return &count
}

func TestARefusedConnectWaitsOneHundredMillisecondsTriesOnceMoreAndAnswersFive(t *testing.T) {
	for name, refusal := range map[string]error{"refused": syscall.ECONNREFUSED, "again": syscall.EAGAIN, "wrapped": &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.EAGAIN)}} {
		r := newRig(t)
		r.stale()
		count := r.dialWith(refusal)
		if got := r.run(); got.Exit != ExitNoNavigator || got.Stdout != "" || !strings.Contains(got.Reason, "no navigator") {
			t.Errorf("%s: %+v", name, got)
		}
		if *count != 2 || len(r.clock.slept) != 1 || r.clock.slept[0] != RetryDelay {
			t.Errorf("%s: dialed %d times and slept %v, want 2 and one 100ms wait", name, *count, r.clock.slept)
		}
	}
}

func TestTheRetryReachesANavigatorThatAppearsInsideTheDelay(t *testing.T) {
	r := newRig(t)
	r.stale()
	attempts := 0
	r.env.Dial = func(path string, deadline time.Time) (net.Conn, error) {
		attempts++
		if attempts == 1 {
			return nil, syscall.ECONNREFUSED
		}
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			buffer := make([]byte, 16)
			server.Read(buffer)
			server.Write([]byte(line("selected", "")))
		}()
		return client, nil
	}
	r.env.PeerUID = func(net.Conn) (uint32, error) { return r.env.UID, nil }
	if got := r.run(); got.Exit != 0 || got.Stdout != "a3f9\n" {
		t.Errorf("%+v", got)
	}
}

func TestTheRetryIsSkippedWhenItsDelayWouldPassTheBudgetAndAllowedWhenItJustFits(t *testing.T) {
	cases := []struct {
		name    string
		elapsed time.Duration
		retries int
	}{
		{"fits with 100 ms to spare", Budget - 200*time.Millisecond, 1},
		{"fits exactly", Budget - RetryDelay, 1},
		{"one nanosecond past", Budget - RetryDelay + 1, 0},
		{"after the budget", Budget + time.Second, 0},
	}
	for _, c := range cases {
		r := newRig(t)
		r.stale()
		started := r.clock.at
		count := 0
		r.env.Dial = func(string, time.Time) (net.Conn, error) {
			count++
			if count == 1 {
				r.clock.at = started.Add(c.elapsed)
			}
			return nil, syscall.ECONNREFUSED
		}
		if got := r.run(); got.Exit != ExitNoNavigator {
			t.Errorf("%s: %+v", c.name, got)
		}
		if count != 1+c.retries || len(r.clock.slept) != c.retries {
			t.Errorf("%s: %d dials, slept %v", c.name, count, r.clock.slept)
		}
	}
}

func TestAConnectThatDoesNotFinishInTheBudgetIsExitOneWithATimeoutMessage(t *testing.T) {
	r := newRig(t)
	r.listen()
	count := r.dialWith(&net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded})
	got := r.run()
	if got.Exit != ExitError || !strings.Contains(got.Reason, "timed out") || *count != 1 || len(r.clock.slept) != 0 {
		t.Errorf("%+v after %d dials", got, *count)
	}
}

func TestASocketThatVanishesBetweenTheCheckAndTheConnectAnswersFiveWithNoRetry(t *testing.T) {
	r := newRig(t)
	r.listen()
	count := r.dialWith(&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ENOENT)})
	if got := r.run(); got.Exit != ExitNoNavigator || *count != 1 || len(r.clock.slept) != 0 {
		t.Errorf("%+v, %d dials", got, *count)
	}
}

func TestAnOtherConnectErrorIsExitOne(t *testing.T) {
	r := newRig(t)
	r.listen()
	r.dialWith(syscall.EACCES)
	if got := r.run(); got.Exit != ExitError || got.Stdout != "" || strings.Contains(got.Reason, "\n") {
		t.Errorf("%+v", got)
	}
}

func TestAPeerThatIsNotTheCurrentUserIsRefusedWithExitOneAndNoRequestIsSent(t *testing.T) {
	r := newRig(t)
	listener := r.listen()
	received := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		buffer := make([]byte, 16)
		n, _ := conn.Read(buffer)
		received <- string(buffer[:n])
	}()
	r.env.Dial = dial
	r.env.Now, r.env.Sleep = time.Now, time.Sleep
	r.env.UID = peeruser.Current()
	r.env.PeerUID = func(net.Conn) (uint32, error) { return peeruser.Current() + 1, nil }
	got := r.run()
	if got.Exit != ExitError || got.Stdout != "" || !strings.Contains(got.Reason, "not run by the current user") {
		t.Errorf("%+v", got)
	}
	if sent := <-received; sent != "" {
		t.Errorf("the query sent %q to a peer it refused", sent)
	}
}

func TestAFolderOrSocketOwnedBySomeoneElseIsExitOneAndAMissingOneIsExitFive(t *testing.T) {
	r := newRig(t)
	if got := r.run(); got.Exit != ExitNoNavigator {
		t.Errorf("no socket: %+v", got)
	}
	r.listen()
	r.env.UID = peeruser.Current() + 1
	if got := r.run(); got.Exit != ExitError {
		t.Errorf("folder of another owner: %+v", got)
	}
	r.env.UID = peeruser.Current()
	os.Chmod(r.paths.Folder, 0o755)
	if got := r.run(); got.Exit != ExitError {
		t.Errorf("folder mode 0755: %+v", got)
	}
	os.Chmod(r.paths.Folder, 0o700)
	os.Remove(r.paths.Socket)
	os.WriteFile(r.paths.Socket, []byte("x"), 0o600)
	if got := r.run(); got.Exit != ExitError {
		t.Errorf("a regular file at the socket path: %+v", got)
	}
	missing := newRig(t)
	os.RemoveAll(missing.paths.Folder)
	if got := missing.run(); got.Exit != ExitNoNavigator {
		t.Errorf("no folder: %+v", got)
	}
	if _, err := os.Lstat(missing.paths.Folder); err == nil {
		t.Error("the query created the folder")
	}
}

func TestASocketPathOverTheLimitIsExitOneNamingThePathAndTheLimitBeforeAnyFileCheck(t *testing.T) {
	r := newRig(t)
	got := Run(Request{Instance: "rex-1", Paths: r.paths, SocketLimit: 10}, r.env)
	if got.Exit != ExitError || !strings.Contains(got.Reason, r.paths.Socket) || !strings.Contains(got.Reason, "10") {
		t.Errorf("%+v", got)
	}
}

func TestAFullBacklogIsRefusedOrEAGAINAndAnswersFiveAfterOneRetry(t *testing.T) {
	r := newRig(t)
	r.listen()
	var held []net.Conn
	t.Cleanup(func() {
		for _, conn := range held {
			conn.Close()
		}
	})
	for len(held) < 4096 {
		conn, err := dialQuickly(r.paths.Socket)
		if err != nil {
			break
		}
		held = append(held, conn)
	}
	if len(held) == 4096 {
		t.Skip("the backlog did not fill")
	}
	r.env.Dial, r.env.Now, r.env.Sleep = dial, time.Now, time.Sleep
	started := time.Now()
	got := r.run()
	if got.Exit != ExitNoNavigator || time.Since(started) < RetryDelay {
		t.Errorf("%+v after %s", got, time.Since(started))
	}
}

func dialQuickly(path string) (net.Conn, error) {
	return dial(path, time.Now().Add(100*time.Millisecond))
}

func TestANavigatorThatClosesWithNoBytesIsExitOneAndASilentOneTimesOut(t *testing.T) {
	r := newRig(t)
	listener := r.listen()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	r.env.Dial, r.env.Now, r.env.Sleep = dial, time.Now, time.Sleep
	if got := r.run(); got.Exit != ExitError || !strings.Contains(got.Reason, "no reply") {
		t.Errorf("%+v", got)
	}
}
