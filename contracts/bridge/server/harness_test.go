//go:build contract_bridge_server

package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const waitFor = 3 * time.Second

const limit = 15 * time.Second

var start = time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

var markedText = model.Render(model.Envelope{ID: "m-9c2e", From: "b7c1", Thread: "main", Kind: model.KindChat, Body: "The build is green."}, model.Agent{Harness: "claude-code", Host: "host-b"})

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

type waiter struct {
	at   time.Time
	fire chan time.Time
}

func newClock() *fakeClock { return &fakeClock{now: start} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Until(deadline time.Time) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	fire := make(chan time.Time, 1)
	if !deadline.After(c.now) {
		fire <- c.now
		return fire
	}
	c.waiters = append(c.waiters, waiter{at: deadline, fire: fire})
	return fire
}

func (c *fakeClock) MoveWithoutFiring(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(by)
}

func (c *fakeClock) Advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(by)
	kept := c.waiters[:0]
	for _, each := range c.waiters {
		if !each.at.After(c.now) {
			each.fire <- c.now
			continue
		}
		kept = append(kept, each)
	}
	c.waiters = kept
}

type fakeSession struct {
	mu        sync.Mutex
	hellos    []model.BridgeClaims
	helloErrs []error
	result    model.BridgeHello
	sends     []model.SendBody
	sendErr   error
	statuses  []model.StatusRequest
	statusErr error
	agents    []model.AgentInfo
	agentsErr error
	onHello   func()
	gate      chan struct{}
	entered   chan string
	calls     int
}

func (s *fakeSession) wait(call string) {
	if s.entered != nil {
		s.entered <- call
	}
	if s.gate != nil {
		<-s.gate
	}
}

func (s *fakeSession) Hello(claims model.BridgeClaims) (model.BridgeHello, error) {
	if s.onHello != nil {
		s.onHello()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.hellos = append(s.hellos, claims)
	if len(s.helloErrs) > 0 {
		err := s.helloErrs[0]
		s.helloErrs = s.helloErrs[1:]
		if err != nil {
			return model.BridgeHello{}, err
		}
	}
	return s.result, nil
}

func (s *fakeSession) Send(body model.SendBody) (model.SendResponse, error) {
	s.wait("send")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.sends = append(s.sends, body)
	if s.sendErr != nil {
		return model.SendResponse{}, s.sendErr
	}
	return model.SendResponse{ID: "m-a011", Seq: 58, Recipients: []string{body.To}}, nil
}

func (s *fakeSession) Agents() ([]model.AgentInfo, error) {
	s.wait("agents")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.agentsErr != nil {
		return nil, s.agentsErr
	}
	return s.agents, nil
}

func (s *fakeSession) Status(request model.StatusRequest) (model.StatusResponse, error) {
	s.wait("status")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.statuses = append(s.statuses, request)
	if s.statusErr != nil {
		return model.StatusResponse{}, s.statusErr
	}
	return model.StatusResponse{Task: request.Task, TaskAt: start}, nil
}

func (s *fakeSession) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type notices struct {
	mu     sync.Mutex
	text   strings.Builder
	writes []string
}

func (n *notices) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.writes = append(n.writes, string(p))
	return n.text.Write(p)
}

const notOneLine = "a notice write that is not one whole line"

func (n *notices) lines() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var lines []string
	for _, write := range n.writes {
		if strings.Count(write, "\n") != 1 || !strings.HasSuffix(write, "\n") {
			lines = append(lines, fmt.Sprintf("%s: %q", notOneLine, write))
			continue
		}
		lines = append(lines, strings.TrimSuffix(write, "\n"))
	}
	return lines
}

func (n *notices) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text.String()
}

type reports struct {
	mu   sync.Mutex
	got  map[string][]model.DeliveryReport
	fail map[string]error
}

func newReports() *reports {
	return &reports{got: map[string][]model.DeliveryReport{}, fail: map[string]error{}}
}

func (r *reports) For(id string) func(model.DeliveryReport) error {
	return func(report model.DeliveryReport) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.got[id] = append(r.got[id], report)
		return r.fail[id]
	}
}

func (r *reports) of(id string) []model.DeliveryReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]model.DeliveryReport(nil), r.got[id]...)
}

type rig struct {
	t       *testing.T
	bridge  Bridge
	session *fakeSession
	clock   *fakeClock
	reports *reports
	notices *notices
	in      *io.PipeWriter
	mu      sync.Mutex
	seen    []message
	lines   []string
	bad     []string
	done    chan error
	drained chan struct{}
}

type setup struct {
	session         *fakeSession
	ignored         []string
	identityFlagSet bool
	limit           time.Duration
	zeroLimit       bool
}

func newRig(t *testing.T, s setup) *rig {
	t.Helper()
	if s.session == nil {
		s.session = &fakeSession{result: model.BridgeHello{ID: "a3f9", Project: "app", ProjectPeers: 1}}
	}
	if s.limit == 0 && !s.zeroLimit {
		s.limit = limit
	}
	r := &rig{t: t, session: s.session, clock: newClock(), reports: newReports(), notices: &notices{}, done: make(chan error, 1), drained: make(chan struct{})}
	r.bridge = newImpl(Options{Session: s.session, Clock: r.clock, Limit: s.limit, Ignored: s.ignored, IdentityFlagSet: s.identityFlagSet})
	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	r.in = inWriter
	go func() { r.done <- r.bridge.Serve(inReader, outWriter, r.notices); close(r.done); outWriter.Close() }()
	go func() {
		scanner := bufio.NewScanner(outReader)
		scanner.Buffer(make([]byte, 1<<20), 1<<20)
		defer close(r.drained)
		for scanner.Scan() {
			line := scanner.Text()
			m, problem := envelope(line)
			r.mu.Lock()
			r.lines = append(r.lines, line)
			r.seen = append(r.seen, m)
			if problem != "" {
				r.bad = append(r.bad, problem+": "+line)
			}
			r.mu.Unlock()
		}
	}()
	t.Cleanup(r.finish)
	return r
}

func envelope(line string) (message, string) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(line), &fields); err != nil {
		return message{}, "not a JSON object"
	}
	var m message
	_ = json.Unmarshal([]byte(line), &m)
	if m.JSONRPC != "2.0" {
		return m, `jsonrpc is not "2.0"`
	}
	_, hasResult := fields["result"]
	_, hasError := fields["error"]
	_, hasID := fields["id"]
	switch {
	case m.Method != "" && (hasID || hasResult || hasError):
		return m, "a notification with an id, a result, or an error"
	case m.Method == "" && (!hasID || hasResult == hasError):
		return m, "a response without an id, or without exactly one of result and error"
	}
	return m, ""
}

func (r *rig) finish() {
	r.in.Close()
	select {
	case <-r.done:
	case <-waitTimer():
		r.t.Errorf("serve did not return after standard input closed")
		return
	}
	select {
	case <-r.drained:
	case <-waitTimer():
		r.t.Errorf("standard output was not closed")
		return
	}
	for _, line := range r.noticeLines() {
		if strings.HasPrefix(line, notOneLine) {
			r.t.Errorf("%s", line)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, problem := range r.bad {
		r.t.Errorf("bad output line, %s", problem)
	}
	responses := map[string]int{}
	for _, m := range r.seen {
		if m.Method == "" && len(m.ID) > 0 && string(m.ID) != "null" {
			responses[string(m.ID)]++
		}
	}
	for id, count := range responses {
		if count != 1 {
			r.t.Errorf("request %s got %d responses", id, count)
		}
	}
}

func (r *rig) write(line string) {
	r.t.Helper()
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(r.in, line+"\n")
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			r.t.Fatalf("write %q: %v", line, err)
		}
	case <-waitTimer():
		r.in.CloseWithError(io.ErrClosedPipe)
		r.t.Fatalf("the bridge did not read %q", line)
	}
}

func (r *rig) call(id int, method string, params any) message {
	r.t.Helper()
	body := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		body["params"] = params
	}
	raw, _ := json.Marshal(body)
	r.write(string(raw))
	return r.response(id)
}

func (r *rig) response(id int) message {
	r.t.Helper()
	want, _ := json.Marshal(id)
	var found message
	r.eventually("a response with id "+string(want), func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, m := range r.seen {
			if m.Method == "" && string(m.ID) == string(want) {
				found = m
				return true
			}
		}
		return false
	})
	return found
}

func (r *rig) notifications(method string) []message {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []message{}
	for _, m := range r.seen {
		if m.Method == method && len(m.ID) == 0 {
			out = append(out, m)
		}
	}
	return out
}

func (r *rig) waitNotifications(method string, count int) []message {
	r.t.Helper()
	var got []message
	r.eventually(method+" notifications", func() bool {
		got = r.notifications(method)
		return len(got) >= count
	})
	return got
}

func (r *rig) waitReport(id string, count int) []model.DeliveryReport {
	r.t.Helper()
	var got []model.DeliveryReport
	r.eventually("a report for "+id, func() bool {
		got = r.reports.of(id)
		return len(got) >= count
	})
	return got
}

func (r *rig) eventually(what string, ok func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(waitFor)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatalf("timed out waiting for %s; output so far:\n%s\nnotices:\n%s", what, strings.Join(r.allLines(), "\n"), r.notices.String())
}

func (r *rig) never(what string, bad func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) {
		if bad() {
			r.t.Fatalf("%s; output so far:\n%s", what, strings.Join(r.allLines(), "\n"))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *rig) allLines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

func (r *rig) hello() {
	r.t.Helper()
	m := r.call(1, "landline/hello", map[string]any{"bridge": 1, "harness": "pi", "session": "s-1"})
	if m.Error != nil {
		r.t.Fatalf("hello failed: %+v", *m.Error)
	}
}

func (r *rig) deliver(id string, readAt time.Time) {
	envelope := model.Envelope{ID: "m-" + id, From: "b7c1", Thread: "main", Kind: model.KindChat, Body: "The build is green."}
	text := model.Render(envelope, model.Agent{Harness: "claude-code", Host: "host-b"})
	r.deliverText(id, text, envelope, readAt)
}

func (r *rig) deliverText(id, text string, envelope model.Envelope, readAt time.Time) {
	r.bridge.Deliver(model.Delivery{ID: id, Kind: model.DeliveryMessage, Text: text, Message: &model.WireEnvelope{
		ID: envelope.ID, From: envelope.From, Thread: envelope.Thread, Kind: envelope.Kind, InReplyTo: envelope.InReplyTo, Text: text,
	}}, readAt, r.reports.For(id))
}

func (r *rig) noticeLines() []string {
	return r.notices.lines()
}

func (r *rig) waitNotice(want string) {
	r.t.Helper()
	r.eventually("the notice line "+want, func() bool { return slices.Contains(r.noticeLines(), want) })
}

func isEmptyObject(raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	object, ok := value.(map[string]any)
	return ok && len(object) == 0
}

func errorCode(t *testing.T, m message) int {
	t.Helper()
	if m.Error == nil {
		t.Fatalf("want an error, got result %s", m.Result)
	}
	return m.Error.Code
}

func decode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return out
}

func waitTimer() <-chan time.Time { return time.After(waitFor) }
