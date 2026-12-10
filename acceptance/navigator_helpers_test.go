package acceptance

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/testsupport/terminal/driver"
)

const (
	navigatorFolderTail = ".local/share/landline/navigators"
	socketPathOverhead  = len("/.local/share/landline/navigators/") + 32 + len(".sock")
	navigatorInterval   = "500ms"
	navigatorGrace      = "1500ms"
	keyPause            = 40 * time.Millisecond
	keyDown             = "\x1b[B"
	keyUp               = "\x1b[A"
	keyControlC         = "\x03"
)

func instanceHash(instance string) string {
	sum := sha256.Sum256([]byte(instance))
	return hex.EncodeToString(sum[:])[:32]
}

func socketPathLimit() int {
	if runtime.GOOS == "darwin" {
		return 103
	}
	return 107
}

func shortHome(t *testing.T, length int) string {
	t.Helper()
	letters := make([]byte, 16)
	if _, err := rand.Read(letters); err != nil {
		t.Fatal(err)
	}
	name := "ll" + hex.EncodeToString(letters)
	if length > 0 {
		name = name[:length-len("/tmp/")]
	} else {
		name = name[:8]
	}
	link := filepath.Join("/tmp", name)
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(link) })
	return link
}

func navigatorFolder(home string) string {
	return filepath.Join(home, filepath.FromSlash(navigatorFolderTail))
}

func socketOf(home, instance string) string {
	return filepath.Join(navigatorFolder(home), instanceHash(instance)+".sock")
}

func lockOf(home, instance string) string {
	return filepath.Join(navigatorFolder(home), instanceHash(instance)+".lock")
}

type navigatorWorld struct {
	*world
	home     string
	hubPID   string
	stoppers map[string]func()
}

func startNavigatorWorld(t *testing.T, extra ...string) *navigatorWorld {
	t.Helper()
	return startNavigatorWorldAt(t, shortHome(t, 0), "", extra...)
}

func startNavigatorWorldAt(t *testing.T, home, addr string, extra ...string) *navigatorWorld {
	t.Helper()
	real := build(t)
	dir := t.TempDir()
	bin := copyBinary(t, real, dir)
	copyBinary(t, mcpOf(real), dir)
	pidFile := filepath.Join(dir, "hub.pid")
	script := "#!/bin/sh\necho $$ > '" + pidFile + "'\nexec '" + serverOf(real) + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, serverName), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w := startHub(t, bin, home, addr, extra...)
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	return &navigatorWorld{world: w, home: home, hubPID: strings.TrimSpace(string(raw))}
}

func (n *navigatorWorld) signalHub(sig syscall.Signal) {
	n.t.Helper()
	var pid int
	for _, digit := range n.hubPID {
		pid = pid*10 + int(digit-'0')
	}
	if err := syscall.Kill(pid, sig); err != nil {
		n.t.Fatal(err)
	}
}

type agentClaim struct {
	id, host, harness, session, project, folder, branch, worktree string
}

func (c agentClaim) body() map[string]string {
	body := map[string]string{"id": c.id, "host": c.host, "harness": c.harness, "session": c.session}
	for key, value := range map[string]string{"project": c.project, "folder": c.folder, "branch": c.branch, "worktree": c.worktree} {
		if value != "" {
			body[key] = value
		}
	}
	return body
}

func claimOf(id, project string) agentClaim {
	return agentClaim{id: id, host: "devbox", harness: "claude-code", session: "s-" + id, project: project}
}

func (n *navigatorWorld) registerClaim(claim agentClaim) string {
	n.t.Helper()
	status, body := n.post("/v1/register", secret, claim.body())
	if status != http.StatusOK {
		n.t.Fatalf("register %s: %d %s", claim.id, status, body)
	}
	var issued struct{ Token string }
	if err := json.Unmarshal([]byte(body), &issued); err != nil || issued.Token == "" {
		n.t.Fatalf("register answer %q: %v", body, err)
	}
	return issued.Token
}

func (n *navigatorWorld) registerClaims(project string, ids ...string) map[string]string {
	n.t.Helper()
	tokens := map[string]string{}
	for _, id := range ids {
		tokens[id] = n.registerClaim(claimOf(id, project))
	}
	return tokens
}

func (n *navigatorWorld) keepAlive(tokens ...string) func() {
	n.t.Helper()
	stop := make(chan struct{})
	var once sync.Once
	end := func() { once.Do(func() { close(stop) }) }
	var group sync.WaitGroup
	group.Add(1)
	client := &http.Client{Timeout: 400 * time.Millisecond}
	go func() {
		defer group.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
			for _, token := range tokens {
				req, _ := http.NewRequest("POST", n.url+"/v1/attach", strings.NewReader("{}"))
				req.Header.Set("Authorization", "Bearer "+token)
				if resp, err := client.Do(req); err == nil {
					resp.Body.Close()
				}
			}
		}
	}()
	n.t.Cleanup(func() { end(); group.Wait() })
	return end
}

func (n *navigatorWorld) keepAliveEach(tokens map[string]string) {
	n.t.Helper()
	n.stoppers = map[string]func(){}
	for id, token := range tokens {
		n.stoppers[id] = n.keepAlive(token)
	}
}

func (n *navigatorWorld) letGo(id string) {
	n.t.Helper()
	n.stoppers[id]()
}

func (n *navigatorWorld) waitSnapshot(instance string) {
	n.t.Helper()
	n.waitSelection(instance, "a first snapshot", func(r selectionResult) bool { return r.reply["snapshot_at"] != nil })
}

func (n *navigatorWorld) waitForgotten(id string) {
	n.t.Helper()
	eventually(n.t, id+" to be forgotten by the server", func() bool { return n.state(id) == "" })
}

type selectionResult struct {
	binResult
	reply map[string]any
}

func (n *navigatorWorld) query(instance string, args ...string) binResult {
	n.t.Helper()
	return runBin(n.t, n.bin, n.env, append([]string{"selection", "--instance", instance}, args...)...)
}

func (n *navigatorWorld) queryJSON(instance string) selectionResult {
	n.t.Helper()
	result := n.query(instance, "--json")
	answer := selectionResult{binResult: result}
	if strings.TrimSpace(result.stdout) != "" {
		if err := json.Unmarshal([]byte(result.stdout), &answer.reply); err != nil {
			n.t.Fatalf("selection --json printed %q: %v", result.stdout, err)
		}
	}
	return answer
}

func (n *navigatorWorld) waitSelection(instance, what string, accepted func(selectionResult) bool) selectionResult {
	n.t.Helper()
	deadline := time.Now().Add(pollDeadline)
	var last selectionResult
	for {
		last = n.queryJSON(instance)
		if accepted(last) {
			return last
		}
		if !time.Now().Before(deadline) {
			n.t.Fatalf("timed out waiting for %s. last answer: exit %d stdout %q stderr %q", what, last.code, last.stdout, last.stderr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (n *navigatorWorld) waitStatus(instance, status string, id string) selectionResult {
	n.t.Helper()
	return n.waitSelection(instance, "status "+status+" for "+id, func(r selectionResult) bool {
		return r.reply["status"] == status && (id == "" || r.reply["id"] == id)
	})
}

func (n *navigatorWorld) expectSelection(instance, status, id string, code int) selectionResult {
	n.t.Helper()
	answer := n.queryJSON(instance)
	got, _ := answer.reply["id"].(string)
	if answer.reply["status"] != status || got != id || answer.code != code {
		n.t.Fatalf("want status %q id %q exit %d, got exit %d stdout %q stderr %q", status, id, code, answer.code, answer.stdout, answer.stderr)
	}
	return answer
}

type navigator struct {
	t        *testing.T
	world    *navigatorWorld
	instance string
	cmd      *exec.Cmd
	terminal *driver.Terminal
	exited   chan struct{}
	waitErr  error
}

func withoutNoColor(env []string) []string {
	var out []string
	for _, pair := range env {
		if !strings.HasPrefix(pair, "NO_COLOR=") && !strings.HasPrefix(pair, "TERM=") {
			out = append(out, pair)
		}
	}
	return append(out, "TERM=xterm-256color", "CLICOLOR_FORCE=1")
}

func (n *navigatorWorld) startNavigatorWith(env []string, args ...string) *navigator {
	n.t.Helper()
	return n.startCommandWith(env, n.bin, args...)
}

func (n *navigatorWorld) atHome(home string) *navigatorWorld {
	copied := *n.world
	copied.config = home
	copied.env = withEnv(n.env, "HOME="+home)
	return &navigatorWorld{world: &copied, home: home, hubPID: n.hubPID}
}

func (n *navigatorWorld) startCommandWith(env []string, name string, args ...string) *navigator {
	n.t.Helper()
	requireTempHome(n.t, env)
	terminal, err := driver.Open(40, 140)
	if err != nil {
		n.t.Fatal(err)
	}
	cmd := exec.Command(name, args...)
	cmd.Env = env
	if err := terminal.Start(cmd); err != nil {
		terminal.Close()
		n.t.Fatal(err)
	}
	nav := &navigator{t: n.t, world: n, cmd: cmd, terminal: terminal, exited: make(chan struct{})}
	go func() { nav.waitErr = cmd.Wait(); close(nav.exited) }()
	n.t.Cleanup(func() {
		cmd.Process.Kill()
		<-nav.exited
		terminal.Close()
	})
	return nav
}

func (n *navigatorWorld) launchNavigator(instance string, args ...string) *navigator {
	n.t.Helper()
	return n.launchNavigatorEvery(navigatorInterval, instance, args...)
}

func (n *navigatorWorld) launchNavigatorEvery(interval, instance string, args ...string) *navigator {
	n.t.Helper()
	full := append([]string{"navigate", "--instance", instance, "--interval", interval}, args...)
	nav := n.startNavigatorWith(withoutNoColor(n.env), full...)
	nav.instance = instance
	return nav
}

func (n *navigatorWorld) startNavigator(instance string, shown ...string) *navigator {
	n.t.Helper()
	nav := n.launchNavigator(instance)
	nav.waitListening()
	for _, id := range shown {
		nav.waitScreen(id)
	}
	return nav
}

func (nav *navigator) waitListening() {
	nav.t.Helper()
	eventually(nav.t, "the navigator to answer", func() bool {
		select {
		case <-nav.exited:
			nav.t.Fatalf("the navigator exited early: %v\n%s", nav.waitErr, nav.terminal.Text())
		default:
		}
		code := nav.world.query(nav.instance).code
		return code == 0 || code == 3 || code == 4
	})
}

func (nav *navigator) waitScreen(text string) {
	nav.t.Helper()
	if err := nav.terminal.WaitForText(text, pollDeadline); err != nil {
		nav.t.Fatalf("%v\n%s", err, nav.terminal.Text())
	}
}

var reverseVideo = regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?7(?:;[0-9;]*)?m`)

func (nav *navigator) rowLine(id string, also ...string) (string, bool) {
	lines := strings.Split(nav.terminal.Raw(), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		text := driver.StripEscapes(lines[index])
		found := strings.Contains(text, id)
		for _, word := range also {
			found = found && strings.Contains(text, word)
		}
		if found {
			return lines[index], true
		}
	}
	return "", false
}

func (nav *navigator) rowLineWithout(id, word string) (string, bool) {
	lines := strings.Split(nav.terminal.Raw(), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		text := driver.StripEscapes(lines[index])
		if strings.Contains(text, id) && !strings.Contains(text, word) {
			return lines[index], true
		}
	}
	return "", false
}

func (nav *navigator) waitLiveRowNotReverse(id, ghostWord string) {
	nav.t.Helper()
	eventually(nav.t, "the live row of "+id+" to show without "+ghostWord+" and without reverse video", func() bool {
		line, found := nav.rowLineWithout(id, ghostWord)
		return found && !reverseVideo.MatchString(line)
	})
}

func (nav *navigator) anyRowReverse(ids ...string) bool {
	for _, id := range ids {
		if line, found := nav.rowLine(id); found && reverseVideo.MatchString(line) {
			return true
		}
	}
	return false
}

func (nav *navigator) waitRowReverse(want bool, id string, also ...string) {
	nav.t.Helper()
	state := map[bool]string{true: "on", false: "off"}[want]
	deadline := time.Now().Add(pollDeadline)
	for time.Now().Before(deadline) {
		line, found := nav.rowLine(id, also...)
		if found && reverseVideo.MatchString(line) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	line, found := nav.rowLine(id, also...)
	nav.t.Fatalf("timed out waiting for the row of %s to be reverse video %s\nrow found: %v\nrow raw: %q\n%s", id, state, found, line, nav.terminal.Text())
}

func (n *navigatorWorld) waitFilter(instance string, filter any) {
	n.t.Helper()
	n.waitSelection(instance, "the filter to read", func(r selectionResult) bool { return r.reply["filter"] == filter })
}

func (nav *navigator) waitScreenMatch(pattern string) {
	nav.t.Helper()
	if err := nav.terminal.WaitForMatch(regexp.MustCompile(pattern), pollDeadline); err != nil {
		nav.t.Fatalf("%v\n%s", err, nav.terminal.Text())
	}
}

func (nav *navigator) press(keys ...string) {
	nav.t.Helper()
	for _, key := range keys {
		if err := nav.terminal.Type(key); err != nil {
			nav.t.Fatal(err)
		}
		time.Sleep(keyPause)
	}
}

func (nav *navigator) flush() {
	nav.t.Helper()
	before := nav.world.queryJSON(nav.instance).reply["filter"]
	nav.press("p")
	nav.world.waitSelection(nav.instance, "the filter to change", func(r selectionResult) bool { return r.reply["filter"] != before })
	for attempt := 0; attempt < 10; attempt++ {
		if nav.world.queryJSON(nav.instance).reply["filter"] == before {
			return
		}
		nav.press("p")
		time.Sleep(3 * keyPause)
	}
	nav.t.Fatal("the filter never cycled back")
}

func (nav *navigator) waitExit(within time.Duration) int {
	nav.t.Helper()
	select {
	case <-nav.exited:
	case <-time.After(within):
		nav.t.Fatalf("the navigator did not exit within %s\n%s", within, nav.terminal.Text())
	}
	var exit *exec.ExitError
	if errors.As(nav.waitErr, &exit) {
		return exit.ExitCode()
	}
	if nav.waitErr != nil {
		nav.t.Fatal(nav.waitErr)
	}
	return 0
}

func (nav *navigator) signal(sig syscall.Signal) {
	nav.t.Helper()
	if err := nav.cmd.Process.Signal(sig); err != nil {
		nav.t.Fatal(err)
	}
}

func (n *navigatorWorld) startRefusedNavigator(instance string) (int, string) {
	n.t.Helper()
	nav := n.launchNavigator(instance)
	code := nav.waitExit(10 * time.Second)
	return code, nav.terminal.Text()
}

type fakeNavigator struct {
	t        *testing.T
	listener *net.UnixListener
	path     string
	mu       sync.Mutex
	requests []string
}

func prepareFolder(t *testing.T, home string) string {
	t.Helper()
	folder := navigatorFolder(home)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{".local", ".local/share", ".local/share/landline", navigatorFolderTail} {
		os.Chmod(filepath.Join(home, step), 0o700)
	}
	return folder
}

func listenAt(t *testing.T, path string) *net.UnixListener {
	t.Helper()
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return listener.(*net.UnixListener)
}

func serveFake(t *testing.T, home, instance string, answer func(request string, conn net.Conn)) *fakeNavigator {
	t.Helper()
	prepareFolder(t, home)
	fake := &fakeNavigator{t: t, path: socketOf(home, instance)}
	fake.listener = listenAt(t, fake.path)
	go func() {
		for {
			conn, err := fake.listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				var request []byte
				one := make([]byte, 1)
				for {
					if _, err := conn.Read(one); err != nil {
						return
					}
					request = append(request, one[0])
					if one[0] == '\n' {
						break
					}
				}
				fake.mu.Lock()
				fake.requests = append(fake.requests, string(request))
				fake.mu.Unlock()
				answer(string(request), conn)
			}()
		}
	}()
	t.Cleanup(func() { fake.listener.Close() })
	return fake
}

func (f *fakeNavigator) seenRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.requests...)
}

func leaveStaleSocket(t *testing.T, home, instance string) string {
	t.Helper()
	prepareFolder(t, home)
	path := socketOf(home, instance)
	listener := listenAt(t, path)
	listener.SetUnlinkOnClose(false)
	listener.Close()
	return path
}

func replyLine(instance, status string, overrides map[string]any) string {
	reply := map[string]any{
		"status": status, "instance": instance, "filter": nil, "server": "127.0.0.1:7777",
		"snapshot_at": "2026-12-07T21:30:02Z", "identity": "unverified", "id": "a3f9", "host": "devbox",
		"harness": "claude-code", "project": "landline", "state": "connected",
	}
	if status == "none" {
		for _, key := range []string{"identity", "id", "host", "harness", "project", "state"} {
			delete(reply, key)
		}
	}
	if status == "gone" {
		delete(reply, "state")
	}
	for key, value := range overrides {
		if value == nil && key != "filter" {
			delete(reply, key)
		} else {
			reply[key] = value
		}
	}
	raw, _ := json.Marshal(reply)
	return string(raw) + "\n"
}

func answerWith(text string) func(string, net.Conn) {
	return func(_ string, conn net.Conn) { conn.Write([]byte(text)) }
}

func oneLine(text string) bool {
	trimmed := strings.TrimSuffix(text, "\n")
	return trimmed != "" && !strings.Contains(trimmed, "\n")
}

func timedQuery(t *testing.T, bin string, env []string, args ...string) (binResult, time.Duration) {
	t.Helper()
	start := time.Now()
	result := runBin(t, bin, env, args...)
	return result, time.Since(start)
}

type queryRig struct {
	t    *testing.T
	bin  string
	home string
	env  []string
}

func newQueryRig(t *testing.T) *queryRig {
	t.Helper()
	home := shortHome(t, 0)
	return &queryRig{t: t, bin: build(t), home: home, env: isolatedEnv(home)}
}

func (r *queryRig) query(instance string, args ...string) binResult {
	r.t.Helper()
	return runBin(r.t, r.bin, r.env, append([]string{"selection", "--instance", instance}, args...)...)
}

const (
	sigStop = syscall.SIGSTOP
	sigCont = syscall.SIGCONT
)

func captureBin(bin string, env []string, args ...string) (binResult, error) {
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	result := binResult{stdout: out.String(), stderr: errb.String()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		result.code, err = exit.ExitCode(), nil
	}
	return result, err
}

func (n *navigatorWorld) runWithOneTerminal(instance string, terminalIn bool) (int, string) {
	n.t.Helper()
	terminal, err := driver.Open(40, 140)
	if err != nil {
		n.t.Fatal(err)
	}
	n.t.Cleanup(terminal.Close)
	cmd := exec.Command(n.bin, "navigate", "--instance", instance)
	cmd.Env = withoutNoColor(n.env)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if terminalIn {
		cmd.Stdin = terminal.Slave()
		cmd.Stdout = &bytes.Buffer{}
	} else {
		cmd.Stdin = strings.NewReader("")
		cmd.Stdout = terminal.Slave()
	}
	if err := cmd.Start(); err != nil {
		n.t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), stderr.String()
		}
		return 0, stderr.String()
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		<-done
		n.t.Fatalf("navigate with one standard stream a terminal ran on instead of exiting 2. stderr: %s", stderr.String())
		return 0, ""
	}
}
