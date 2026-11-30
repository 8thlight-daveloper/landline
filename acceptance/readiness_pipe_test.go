package acceptance

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	readyVariable      = "LANDLINE_READY_FD"
	deadlineLine       = "The switchboard did not report that it listens within 20 seconds. If landline-switchboard is older than landline, run just install."
	ignoredReadyLine   = "landline-switchboard: LANDLINE_READY_FD is not an open pipe that the switchboard can write to, so it is ignored"
	promptly           = 10 * time.Second
	standInSourcePath  = "./acceptance/testdata/readiness-standin"
	callersReadyNumber = "77"
)

var (
	standInMu  sync.Mutex
	standInDir string
)

func standInSwitchboard(t *testing.T) string {
	t.Helper()
	standInMu.Lock()
	defer standInMu.Unlock()
	if standInDir == "" {
		dir, err := os.MkdirTemp("", "landline-standin-")
		if err != nil {
			t.Fatal(err)
		}
		buildOne(t, dir, switchboardName, "..", standInSourcePath, "")
		standInDir = dir
	}
	return filepath.Join(standInDir, switchboardName)
}

type standInHome struct {
	*configuredHome
	record string
}

func newStandInHome(t *testing.T, mode string) *standInHome {
	t.Helper()
	c := newConfiguredHome(t, "")
	c.bin = copyBinary(t, build(t), t.TempDir())
	standInOnPath := filepath.Dir(copyBinary(t, standInSwitchboard(t), t.TempDir()))
	record := filepath.Join(c.home, "standin-record")
	c.env = withEnv(c.env, pathWith(standInOnPath, os.Getenv("PATH")), "STANDIN_MODE="+mode, "STANDIN_RECORD="+record)
	t.Cleanup(func() {
		if raw, err := os.ReadFile(record + ".holder"); err == nil {
			if pid, err := strconv.Atoi(string(raw)); err == nil {
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	return &standInHome{configuredHome: c, record: record}
}

func (h *standInHome) withoutSavedAddress() {
	h.t.Helper()
	h.writeConfig("secret = \"" + secret + "\"\n")
}

func (h *standInHome) savedAnAddress() bool {
	return strings.Contains(h.configText(), "port")
}

func (h *standInHome) observed() map[string]string {
	h.t.Helper()
	seen := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(readFileOrFail(h.t, h.record)), "\n") {
		name, value, _ := strings.Cut(line, "=")
		seen[name] = value
	}
	return seen
}

func (h *standInHome) standInPID() int {
	h.t.Helper()
	pid, err := strconv.Atoi(h.observed()["pid"])
	if err != nil {
		h.t.Fatalf("the stand-in recorded no pid: %v", err)
	}
	return pid
}

func processIsGone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func timedLandline(c *configuredHome, args ...string) (binResult, time.Duration) {
	c.t.Helper()
	began := time.Now()
	result := c.landline(args...)
	return result, time.Since(began)
}

func requireStartFailure(t *testing.T, result binResult, took time.Duration, shown string) {
	t.Helper()
	if result.code != 1 || !strings.Contains(result.stderr, "the switchboard did not start:\n") || strings.Contains(result.stdout, "is running") {
		t.Errorf("up: %d stdout %q stderr %q, want exit 1, the start's failure, and no report that it runs", result.code, result.stdout, result.stderr)
	}
	if !strings.Contains(result.stderr, shown) {
		t.Errorf("up did not show the switchboard's output %q: %q", shown, result.stderr)
	}
	if strings.Contains(result.stderr, deadlineLine) || took > promptly {
		t.Errorf("up took %v and printed %q, want the failure of an exit and not the failure of the deadline", took, result.stderr)
	}
}

func TestUpReportsThatTheSwitchboardRunsAndSavesItsAddressWhenAStandInWritesTheByteOneAndPrintsNoListeningLine(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "ready")
	h.withoutSavedAddress()
	result, _ := timedLandline(h.configuredHome, "server", "up", "--addr", h.addr)
	if result.code != 0 || !strings.Contains(result.stdout, "the switchboard is running (pid ") || !strings.Contains(result.stdout, "at http://"+h.addr) {
		t.Fatalf("up: %+v, want exit 0 and the report that the switchboard runs at %s", result, h.addr)
	}
	if !strings.Contains(h.configText(), "port = "+h.port) {
		t.Errorf("up did not save the address %s: %q", h.addr, h.configText())
	}
	if strings.Contains(h.switchboardOut(), "listening on") {
		t.Errorf("the stand-in printed a listening line, so the test does not judge readiness without it: %q", h.switchboardOut())
	}
}

func TestUpIgnoresEveryByteAfterTheFirstOneAndReportsThatTheSwitchboardRunsWhileTheDescriptorStaysOpen(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "ready-then-more-bytes")
	h.withoutSavedAddress()
	result, took := timedLandline(h.configuredHome, "server", "up", "--addr", h.addr)
	if result.code != 0 || !strings.Contains(result.stdout, "the switchboard is running (pid ") || took > promptly {
		t.Fatalf("up took %v: %+v, want exit 0 and the report that the switchboard runs", took, result)
	}
	if !strings.Contains(h.configText(), "port = "+h.port) {
		t.Errorf("up did not save the address %s: %q", h.addr, h.configText())
	}
}

func TestRestartReportsThatTheSwitchboardRunsWhenAStandInWritesTheByteOneAndPrintsNoListeningLine(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "ready")
	result, _ := timedLandline(h.configuredHome, "server", "restart")
	if result.code != 0 || !strings.Contains(result.stdout, "the switchboard is running (pid ") {
		t.Fatalf("restart: %+v, want exit 0 and the report that the switchboard runs", result)
	}
}

func TestUpGivesTheSwitchboardOneReadyVariableNamingAnOpenPipeAboveStandardErrorEvenWhenItsOwnEnvironmentHoldsAnother(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "ready")
	h.env = withEnv(h.env, readyVariable+"="+callersReadyNumber)
	if result, _ := timedLandline(h.configuredHome, "server", "up"); result.code != 0 {
		t.Fatalf("up: %+v", result)
	}
	seen := h.observed()
	number, err := strconv.Atoi(seen["value"])
	if seen["entries"] != "1" {
		t.Errorf("the switchboard's environment holds %s entries of %s, want exactly one", seen["entries"], readyVariable)
	}
	if err != nil || len(seen["value"]) > 3 || strings.HasPrefix(seen["value"], "0") || number < 3 || number > 999 || seen["value"] == callersReadyNumber {
		t.Errorf("%s is %q, want 1 to 3 digits, no leading zero, 3 or more, and not the caller's %s", readyVariable, seen["value"], callersReadyNumber)
	}
	if seen["pipe"] != "true" {
		t.Errorf("descriptor %s is not an open pipe: %v", seen["value"], seen)
	}
}

func TestUpReportsTheFailureOfTheDeadlineAfterTwentySecondsAndStopsAStandInThatPrintsTheListeningLineAndWritesNoByte(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "listening-line-only")
	h.withoutSavedAddress()
	result, took := timedLandline(h.configuredHome, "server", "up", "--addr", h.addr)
	if result.code != 1 || strings.Contains(result.stdout, "is running") {
		t.Errorf("up: %d stdout %q, want exit 1 and no report that the switchboard runs", result.code, result.stdout)
	}
	if took < 19*time.Second || took > 30*time.Second {
		t.Errorf("up took %v, want the 20 second deadline", took)
	}
	failure := "the switchboard did not start:\n"
	at := strings.Index(result.stderr, failure)
	shown := strings.Index(result.stderr, listeningPrefix)
	extra := strings.Index(result.stderr, deadlineLine+"\n")
	if at != 0 || shown < at || extra < shown {
		t.Errorf("up printed %q, want %q, then the switchboard's output, then %q", result.stderr, failure, deadlineLine)
	}
	if strings.Contains(result.stderr, "The address comes from") {
		t.Errorf("the failure of the deadline carries the advice for a taken address: %q", result.stderr)
	}
	if !processIsGone(h.standInPID()) {
		t.Errorf("the stand-in still runs after up reported the failure")
	}
	if h.savedAnAddress() {
		t.Errorf("up saved an address for a switchboard that never reported: %q", h.configText())
	}
}

func TestUpAddsTheAdviceForATakenAddressOnlyWhenTheSwitchboardExitsThreeAndNoAddrFlagWasGiven(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		mode      string
		args      []string
		wantAdvic bool
	}{
		"exit status 3 and no --addr": {"exit3", nil, true},
		"exit status 3 with --addr":   {"exit3", []string{"--addr", "ADDR"}, false},
		"exit status 1 and no --addr": {"exit1", nil, false},
		"exit status 1 with --addr":   {"exit1", []string{"--addr", "ADDR"}, false},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newStandInHome(t, each.mode)
			args := []string{"server", "up"}
			for _, arg := range each.args {
				args = append(args, strings.Replace(arg, "ADDR", h.addr, 1))
			}
			result, took := timedLandline(h.configuredHome, args...)
			requireStartFailure(t, result, took, "landline-switchboard: ")
			advice := "The address comes from " + configTomlOf(h.home) + ". If it names a switchboard on another machine, edit host and port there to run one here, or pass --addr host:port.\n"
			if got := strings.Contains(result.stderr, advice); got != each.wantAdvic {
				t.Errorf("advice for a taken address present %v, want %v: %q", got, each.wantAdvic, result.stderr)
			}
		})
	}
}

func TestUpWaitsForTheExitAndReportsItsFailureWhenAStandInClosesTheDescriptorWithoutAByteAndKeepsRunning(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "close-then-exit")
	h.withoutSavedAddress()
	result, took := timedLandline(h.configuredHome, "server", "up", "--addr", h.addr)
	requireStartFailure(t, result, took, "standin: still running after the descriptor closed")
	if h.savedAnAddress() {
		t.Errorf("up saved an address for a switchboard that exited: %q", h.configText())
	}
}

func TestUpReportsTheFailurePromptlyWhenTheSwitchboardExitsWhileAChildItStartedKeepsTheWriteEndOpen(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "exit-with-child-holding")
	h.withoutSavedAddress()
	result, took := timedLandline(h.configuredHome, "server", "up", "--addr", h.addr)
	requireStartFailure(t, result, took, "standin: exited while a child holds the descriptor")
	if h.savedAnAddress() {
		t.Errorf("up saved an address for a switchboard that exited: %q", h.configText())
	}
}

func TestUpDoesNotTakeAFirstByteOtherThanOneAsReadinessEvenWhenAOneFollowsIt(t *testing.T) {
	t.Parallel()
	h := newStandInHome(t, "wrong-first-byte")
	h.withoutSavedAddress()
	result, took := timedLandline(h.configuredHome, "server", "up", "--addr", h.addr)
	requireStartFailure(t, result, took, "standin: exited after writing 2 and then 1")
	if h.savedAnAddress() {
		t.Errorf("up saved an address after a first byte that was not 1: %q", h.configText())
	}
}

type readyPipeRun struct {
	cmd    *exec.Cmd
	stderr *syncBuffer
	exited chan struct{}
	code   int
}

func (c *configuredHome) startWithDescriptors(extra []*os.File, env []string, args ...string) *readyPipeRun {
	c.t.Helper()
	requireTempHome(c.t, env)
	cmd := exec.Command(switchboardOf(c.bin), args...)
	cmd.Env, cmd.Dir, cmd.ExtraFiles = env, c.home, extra
	run := &readyPipeRun{cmd: cmd, stderr: &syncBuffer{}, exited: make(chan struct{})}
	cmd.Stderr = run.stderr
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	go func() {
		cmd.Wait()
		run.code = cmd.ProcessState.ExitCode()
		close(run.exited)
	}()
	c.t.Cleanup(func() { cmd.Process.Kill(); <-run.exited })
	return run
}

func (r *readyPipeRun) printed(t *testing.T, what, want string) {
	t.Helper()
	eventually(t, what, func() bool { return strings.Contains(r.stderr.String(), want) })
}

func (r *readyPipeRun) hasLine(line string) bool {
	return slicesContains(strings.Split(r.stderr.String(), "\n"), line)
}

func slicesContains(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}

func readWithin(r *os.File, wait time.Duration) (string, error) {
	r.SetReadDeadline(time.Now().Add(wait))
	buffer := make([]byte, 16)
	n, err := r.Read(buffer)
	return string(buffer[:n]), err
}

func drainUntilEnd(t *testing.T, r *os.File) string {
	t.Helper()
	var got strings.Builder
	for {
		text, err := readWithin(r, pollDeadline)
		got.WriteString(text)
		if errors.Is(err, io.EOF) {
			return got.String()
		}
		if err != nil {
			t.Fatalf("the read end did not reach its end: %v after %q", err, got.String())
		}
	}
}

func TestTheSwitchboardWritesTheByteOneAfterItListensThenClosesTheDescriptorAndKeepsRunning(t *testing.T) {
	t.Parallel()
	c := newConfiguredHome(t, "")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	run := c.startWithDescriptors([]*os.File{w}, withEnv(c.env, readyVariable+"=3"), "--addr", c.addr)
	w.Close()
	first, err := readWithin(r, pollDeadline)
	if err != nil || first != "1" {
		t.Fatalf("the first read gave %q and %v, want the byte 1", first, err)
	}
	if !answers(c.addr) {
		t.Errorf("the switchboard wrote the byte before %s accepted connections", c.addr)
	}
	if rest := drainUntilEnd(t, r); rest != "" {
		t.Errorf("the switchboard wrote %q after the byte 1, want nothing more", rest)
	}
	select {
	case <-run.exited:
		t.Errorf("the switchboard exited after the byte: %s", run.stderr.String())
	default:
	}
	run.printed(t, "the listening line", listeningPrefix)
	if strings.Contains(run.stderr.String(), readyVariable) {
		t.Errorf("the switchboard named %s for a valid pipe: %q", readyVariable, run.stderr.String())
	}
}

func TestTheSwitchboardNeverWritesTheByteWhenItCannotListenOrFailsToStart(t *testing.T) {
	t.Parallel()
	cases := map[string]func(c *configuredHome, taken string) ([]string, int){
		"an address another process holds": func(c *configuredHome, taken string) ([]string, int) {
			return []string{"--addr", taken}, 3
		},
		"a log that cannot be opened": func(c *configuredHome, taken string) ([]string, int) {
			return []string{"--addr", c.addr, "--log", filepath.Join(c.blocker(), "log.jsonl")}, 1
		},
	}
	for name, argsOf := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newConfiguredHome(t, "")
			holder, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { holder.Close() })
			args, wantCode := argsOf(c, holder.Addr().String())
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			run := c.startWithDescriptors([]*os.File{w}, withEnv(c.env, readyVariable+"=3"), args...)
			w.Close()
			if got := drainUntilEnd(t, r); got != "" {
				t.Errorf("the switchboard wrote %q to the descriptor, want no byte", got)
			}
			<-run.exited
			if run.code != wantCode {
				t.Errorf("exit status %d, want %d: %s", run.code, wantCode, run.stderr.String())
			}
		})
	}
}

func TestASwitchboardWithAnInvalidOrUnsafeReadyVariableStillListensSaysSoOnStandardErrorAndLeavesTheDescriptorAlone(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]string{
		"letters": "abc", "zero": "0", "one": "1", "two": "2", "a leading zero": "03", "a plus sign": "+3",
		"a leading space": " 3", "four digits": "1000", "twenty digits": "99999999999999999999", "a minus sign": "-3",
		"a number that names no open descriptor": "4",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newConfiguredHome(t, "")
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			run := c.startWithDescriptors([]*os.File{w}, withEnv(c.env, readyVariable+"="+value), "--addr", c.addr)
			w.Close()
			c.checkIgnored(run)
			if got, err := readWithin(r, 300*time.Millisecond); got != "" || !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Errorf("%s=%q: the pipe gave %q and %v, want no byte and an open write end", readyVariable, value, got, err)
			}
		})
	}
	t.Run("a regular file", func(t *testing.T) {
		t.Parallel()
		c := newConfiguredHome(t, "")
		file, err := os.Create(c.path("ready-target"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		run := c.startWithDescriptors([]*os.File{file}, withEnv(c.env, readyVariable+"=3"), "--addr", c.addr)
		c.checkIgnored(run)
		if got := readFileOrFail(t, c.path("ready-target")); got != "" {
			t.Errorf("the switchboard wrote %q to a regular file, want nothing", got)
		}
	})
	t.Run("the read end of a pipe", func(t *testing.T) {
		t.Parallel()
		c := newConfiguredHome(t, "")
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		run := c.startWithDescriptors([]*os.File{r}, withEnv(c.env, readyVariable+"=3"), "--addr", c.addr)
		r.Close()
		c.checkIgnored(run)
		if _, err := w.Write([]byte("x")); err != nil {
			t.Errorf("the switchboard closed the read end it was pointed at: %v", err)
		}
	})
}

func (c *configuredHome) checkIgnored(run *readyPipeRun) {
	c.t.Helper()
	run.printed(c.t, "the line that the variable is ignored", ignoredReadyLine)
	run.printed(c.t, "the listening line", listeningPrefix)
	if !run.hasLine(ignoredReadyLine) {
		c.t.Errorf("standard error holds no line equal to %q: %q", ignoredReadyLine, run.stderr.String())
	}
	if !answers(c.addr) {
		c.t.Errorf("the switchboard does not listen at %s", c.addr)
	}
	lock, err := os.Open(c.dataFile("switchboard.lock"))
	if err != nil {
		c.t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		c.t.Errorf("the lock file no longer holds: %v", err)
	}
}

func TestASwitchboardStartedWithoutTheReadyVariableWritesNoLineAboutItAndListensAsBefore(t *testing.T) {
	t.Parallel()
	c := newConfiguredHome(t, "")
	p := c.startSwitchboard("--addr", c.addr)
	eventually(t, "the listening line", func() bool { return strings.Contains(p.stderr.String(), listeningPrefix) })
	if strings.Contains(p.stderr.String(), readyVariable) {
		t.Errorf("the switchboard named %s with the variable unset: %q", readyVariable, p.stderr.String())
	}
}
