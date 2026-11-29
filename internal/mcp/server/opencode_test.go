package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const (
	sessionAlpha = "ses_alpha1"
	sessionBravo = "ses_bravo2"
)

type fakeAgent struct {
	*fakeHub
	id     string
	closed atomic.Bool
}

func (a *fakeAgent) ID() string { return a.id }

func (a *fakeAgent) Project() (string, bool) { return "landline", false }

func (a *fakeAgent) Close() { a.closed.Store(true) }

type opener struct {
	mu     sync.Mutex
	hubs   map[string][]*fakeHub
	opened []string
	agents map[string][]*fakeAgent
	block  map[string]chan struct{}
}

func newOpener() *opener {
	return &opener{hubs: map[string][]*fakeHub{}, agents: map[string][]*fakeAgent{}, block: map[string]chan struct{}{}}
}

func (o *opener) queue(session string, hub *fakeHub) {
	o.hubs[session] = append(o.hubs[session], hub)
}

func (o *opener) open(harness, session string) (AgentHub, error) {
	if harness != "opencode" {
		return nil, fmt.Errorf("harness %q", harness)
	}
	o.mu.Lock()
	gate := o.block[session]
	o.opened = append(o.opened, session)
	var hub *fakeHub
	if queued := o.hubs[session]; len(queued) > 0 {
		hub, o.hubs[session] = queued[0], queued[1:]
	} else {
		hub = &fakeHub{}
	}
	agent := &fakeAgent{fakeHub: hub, id: "agent-" + session}
	o.agents[session] = append(o.agents[session], agent)
	o.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return agent, nil
}

func (o *opener) openCount() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.opened)
}

func (o *opener) agent(session string, n int) *fakeAgent {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.agents[session]) <= n {
		return nil
	}
	return o.agents[session][n]
}

type notices struct {
	mu    sync.Mutex
	lines []string
}

func (n *notices) add(line string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.lines = append(n.lines, line)
}

func (n *notices) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.lines...)
}

var errGone = errors.New("Error: SessionNotFoundError: session ses_alpha1 not found")

func opencodeOptions(o *opener, waker Waker) Options {
	return Options{
		OpenAgent: o.open, OpencodeWaker: waker, Sleep: func(time.Duration) {},
		SessionGone: func(err error) bool { return err == errGone },
	}
}

func (h *harness) initialize(client string) {
	h.t.Helper()
	h.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"clientInfo":{"name":%q,"version":"2.2.6"}}}`, client))
	h.awaitReply()
}

func sessionCall(id int, session, name, arguments string) string {
	meta := ""
	if session != "" {
		meta = fmt.Sprintf(`,"_meta":{"ai.opencode/sessionID":%q}`, session)
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s%s}}`, id, name, arguments, meta)
}

func (h *harness) callText(id int, session, name, arguments string) (string, bool) {
	h.t.Helper()
	h.send(sessionCall(id, session, name, arguments))
	return textOf(h.t, h.nextLine())
}

func textOf(t *testing.T, line string) (string, bool) {
	t.Helper()
	var r reply
	if err := json.Unmarshal([]byte(line), &r); err != nil {
		t.Fatalf("not JSON: %q", line)
	}
	return resultText(t, r)
}

func allText(t *testing.T, line string) string {
	t.Helper()
	var r reply
	if err := json.Unmarshal([]byte(line), &r); err != nil {
		t.Fatalf("not JSON: %q", line)
	}
	var texts []string
	for _, part := range r.Result["content"].([]any) {
		texts = append(texts, part.(map[string]any)["text"].(string))
	}
	return strings.Join(texts, "\n")
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func holdUntil(gate chan struct{}, deliveries ...model.Delivery) streamStep {
	return func(ctx context.Context, handle func(model.Delivery)) error {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
		for _, delivery := range deliveries {
			handle(delivery)
		}
		<-ctx.Done()
		return ctx.Err()
	}
}

func TestACallThatNamesNoOpencodeSessionIsAToolErrorAndChangesNothing(t *testing.T) {
	t.Parallel()
	for name, session := range map[string]string{
		"no id": "", "wrong prefix": "abc_123", "empty after prefix": "ses_", "dash": "ses_a-b", "space": "ses_a b",
	} {
		o := newOpener()
		h := start(t, &fakeHub{}, opencodeOptions(o, &fakeWaker{}))
		h.initialize("opencode")
		text, isError := h.callText(1, session, "landline_register", `{"model":"m"}`)
		if !isError || text != "this call names no opencode session" {
			t.Fatalf("%s: got %q, error %v", name, text, isError)
		}
		if o.openCount() != 0 {
			t.Fatalf("%s: a call with no session opened an agent", name)
		}
		h.stop()
	}
}

func TestACallWhoseSessionIDIsNotAStringNamesNoSession(t *testing.T) {
	t.Parallel()
	o := newOpener()
	h := start(t, &fakeHub{}, opencodeOptions(o, &fakeWaker{}))
	h.initialize("opencode")
	h.send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"landline_agents","arguments":{},"_meta":{"ai.opencode/sessionID":7}}}`)
	text, isError := textOf(t, h.nextLine())
	if !isError || text != "this call names no opencode session" || o.openCount() != 0 {
		t.Fatalf("got %q, error %v, opened %d", text, isError, o.openCount())
	}
	h.stop()
}

func TestTwoOpencodeSessionsRegisterAndReceiveApart(t *testing.T) {
	t.Parallel()
	o := newOpener()
	alphaGate, bravoGate := make(chan struct{}), make(chan struct{})
	alphaText, bravoText := marked("from: x\n\nfor alpha"), marked("from: x\n\nfor bravo")
	alpha := &fakeHub{reports: make(chan reportCall, 2), attachResponse: model.AttachResponse{ID: "agent-" + sessionAlpha},
		steps: []streamStep{holdUntil(alphaGate, messageDelivery("m-a", model.WireEnvelope{From: "x", Text: alphaText}))}}
	bravo := &fakeHub{reports: make(chan reportCall, 2), attachResponse: model.AttachResponse{ID: "agent-" + sessionBravo},
		steps: []streamStep{holdUntil(bravoGate, messageDelivery("m-b", model.WireEnvelope{From: "x", Text: bravoText}))}}
	o.queue(sessionAlpha, alpha)
	o.queue(sessionBravo, bravo)
	waker := &fakeWaker{}
	h := start(t, &fakeHub{}, opencodeOptions(o, waker))
	h.initialize("opencode")
	h.becomeReady()

	h.callText(1, sessionAlpha, "landline_register", `{"model":"alpha-model"}`)
	h.callText(2, sessionBravo, "landline_register", `{"model":"bravo-model"}`)

	if len(alpha.attached) != 1 || alpha.attached[0].Model != "alpha-model" || len(bravo.attached) != 1 || bravo.attached[0].Model != "bravo-model" {
		t.Fatalf("each session registers with its own claims: %+v %+v", alpha.attached, bravo.attached)
	}
	close(alphaGate)
	if got := waitReport(t, alpha); !got.report.OK {
		t.Fatalf("alpha report %+v", got)
	}
	if wakes := waker.wakes(); len(wakes) != 1 || wakes[0] != [2]string{sessionAlpha, alphaText} {
		t.Fatalf("wakes after alpha's delivery: %v", wakes)
	}
	close(bravoGate)
	if got := waitReport(t, bravo); !got.report.OK {
		t.Fatalf("bravo report %+v", got)
	}
	if wakes := waker.wakes(); len(wakes) != 2 || wakes[1] != [2]string{sessionBravo, bravoText} {
		t.Fatalf("wakes after bravo's delivery: %v", wakes)
	}
	h.stop()
	if !o.agent(sessionAlpha, 0).closed.Load() || !o.agent(sessionBravo, 0).closed.Load() {
		t.Fatalf("shutdown must close every agent so its session file goes")
	}
}

func TestEachSessionKeepsItsOwnRegisterReminder(t *testing.T) {
	t.Parallel()
	o := newOpener()
	h := start(t, &fakeHub{}, opencodeOptions(o, &fakeWaker{}))
	h.initialize("opencode")
	h.callText(1, sessionAlpha, "landline_register", `{"model":"m"}`)
	h.send(sessionCall(2, sessionAlpha, "landline_agents", `{}`))
	alphaText := allText(t, h.nextLine())
	h.send(sessionCall(3, sessionBravo, "landline_agents", `{}`))
	bravoText := allText(t, h.nextLine())
	if strings.Contains(alphaText, "You have not told Landline") {
		t.Fatalf("alpha registered and still got the reminder: %q", alphaText)
	}
	if !strings.Contains(bravoText, "You have not told Landline") {
		t.Fatalf("bravo never registered and got no reminder: %q", bravoText)
	}
	h.stop()
}

func TestOpencodeModeRegistersNoAgentOfItsOwnAndRunsNoRunnerBeforeACall(t *testing.T) {
	t.Parallel()
	o := newOpener()
	base := &fakeHub{}
	readied := make(chan struct{}, 1)
	options := opencodeOptions(o, &fakeWaker{})
	options.OnReady = func() { readied <- struct{}{} }
	h := start(t, base, options)
	h.initialize("opencode")
	h.becomeReady()
	time.Sleep(20 * time.Millisecond)
	select {
	case <-readied:
		t.Fatal("opencode mode ran OnReady, which registers an agent of its own")
	default:
	}
	if base.streamCalls() != 0 || o.openCount() != 0 {
		t.Fatalf("the process held an agent before any call: streams %d, opened %d", base.streamCalls(), o.openCount())
	}
	h.stop()
}

func TestAsRefusesEveryToolCallUnderOpencode(t *testing.T) {
	t.Parallel()
	o := newOpener()
	options := opencodeOptions(o, &fakeWaker{})
	options.AsApplied = true
	h := start(t, &fakeHub{}, options)
	h.initialize("opencode")
	for i, name := range []string{"landline_agents", "landline_register", "landline_status", "landline_send"} {
		text, isError := h.callText(i+1, sessionAlpha, name, `{"model":"m","task":"t","to":"x","body":"b"}`)
		if !isError || text != "--as and LANDLINE_AS do not apply to opencode" {
			t.Fatalf("%s: got %q, error %v", name, text, isError)
		}
	}
	if o.openCount() != 0 {
		t.Fatal("a refused call opened an agent")
	}
	h.stop()
}

func TestTheCodexPathsAreRefusedUnderOpencode(t *testing.T) {
	t.Parallel()
	o := newOpener()
	challenge := model.Delivery{ID: "d-c", Kind: model.DeliveryChallenge, Target: "thread", Text: "code 1234"}
	gate := make(chan struct{})
	hub := &fakeHub{reports: make(chan reportCall, 2), steps: []streamStep{holdUntil(gate, challenge)}}
	o.queue(sessionAlpha, hub)
	waker := &fakeWaker{}
	h := start(t, &fakeHub{}, opencodeOptions(o, waker))
	h.initialize("opencode")
	for i, arguments := range []string{`{"codex_thread":"t1"}`, `{"model":"m","code":"1234"}`, `{"model":"m","codex_thread":"t1","code":"1234"}`} {
		text, isError := h.callText(i+1, sessionAlpha, "landline_register", arguments)
		if !isError || text == "" {
			t.Fatalf("%s: got %q, error %v", arguments, text, isError)
		}
	}
	if len(hub.attached) != 0 {
		t.Fatalf("a refused Codex register reached the switchboard: %+v", hub.attached)
	}
	h.callText(4, sessionAlpha, "landline_agents", `{}`)
	close(gate)
	got := waitReport(t, hub)
	if got.report.OK || got.report.Error != "it cannot run a Codex wake" {
		t.Fatalf("challenge report %+v", got)
	}
	if len(waker.wakes()) != 0 {
		t.Fatalf("a challenge ran a wake: %v", waker.wakes())
	}
	h.stop()
}

func TestAnAgentIsDroppedAfterTheNotFoundResultAndRegistersAgainOnTheNextCall(t *testing.T) {
	t.Parallel()
	o := newOpener()
	gate := make(chan struct{})
	text := marked("from: x\n\nhello")
	stopped := make(chan struct{})
	first := &fakeHub{reports: make(chan reportCall, 2), steps: []streamStep{func(ctx context.Context, handle func(model.Delivery)) error {
		<-gate
		handle(messageDelivery("m-1", model.WireEnvelope{From: "x", Text: text}))
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}}}
	o.queue(sessionAlpha, first)
	waker := &fakeWaker{err: errGone}
	h := start(t, &fakeHub{}, opencodeOptions(o, waker))
	h.initialize("opencode")
	h.callText(1, sessionAlpha, "landline_agents", `{}`)
	close(gate)
	got := waitReport(t, first)
	if got.report.OK || got.report.Error != errGone.Error() {
		t.Fatalf("report %+v, want opencode's own text", got)
	}
	select {
	case <-stopped:
	case <-time.After(waitLimit):
		t.Fatal("the agent's runner kept running after the not-found result")
	}
	waitFor(t, "the dropped agent to close", o.agent(sessionAlpha, 0).closed.Load)
	h.callText(2, sessionAlpha, "landline_agents", `{}`)
	if o.openCount() != 2 {
		t.Fatalf("the next call must open a new agent, opened %d", o.openCount())
	}
	h.stop()
}

func TestAnOrdinaryWakeFailureKeepsTheAgent(t *testing.T) {
	t.Parallel()
	o := newOpener()
	gate := make(chan struct{})
	hub := &fakeHub{reports: make(chan reportCall, 2), steps: []streamStep{holdUntil(gate, messageDelivery("m-1", model.WireEnvelope{From: "x", Text: marked("hi")}))}}
	o.queue(sessionAlpha, hub)
	h := start(t, &fakeHub{}, opencodeOptions(o, &fakeWaker{err: errors.New("connect ECONNREFUSED")}))
	h.initialize("opencode")
	h.callText(1, sessionAlpha, "landline_agents", `{}`)
	close(gate)
	if got := waitReport(t, hub); got.report.OK || got.report.Error != "connect ECONNREFUSED" {
		t.Fatalf("report %+v", got)
	}
	h.callText(2, sessionAlpha, "landline_agents", `{}`)
	if o.openCount() != 1 || o.agent(sessionAlpha, 0).closed.Load() {
		t.Fatalf("a failure other than not-found dropped the agent")
	}
	h.stop()
}

func TestAMessageWithNoOpencodeWakerFailsTheDelivery(t *testing.T) {
	t.Parallel()
	o := newOpener()
	gate := make(chan struct{})
	hub := &fakeHub{reports: make(chan reportCall, 2), steps: []streamStep{holdUntil(gate, messageDelivery("m-1", model.WireEnvelope{From: "x", Text: marked("hi")}))}}
	o.queue(sessionAlpha, hub)
	h := start(t, &fakeHub{}, opencodeOptions(o, nil))
	h.initialize("opencode")
	h.callText(1, sessionAlpha, "landline_agents", `{}`)
	close(gate)
	if got := waitReport(t, hub); got.report.OK || got.report.Error != "it has no way to reach its opencode session" {
		t.Fatalf("report %+v", got)
	}
	h.stop()
}

func TestTheIgnoredSettingsGetOneNoticeNamingEach(t *testing.T) {
	t.Parallel()
	var seen notices
	options := opencodeOptions(newOpener(), &fakeWaker{})
	options.Notify = seen.add
	options.Ignored = []string{"--folder", "LANDLINE_MODEL", "AI_AGENT"}
	h := start(t, &fakeHub{}, options)
	h.initialize("opencode")
	h.stop()
	var found []string
	for _, line := range seen.all() {
		if strings.Contains(line, "ignores") {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one notice, got %q", seen.all())
	}
	for _, name := range options.Ignored {
		if !strings.Contains(found[0], name) {
			t.Fatalf("notice %q does not name %s", found[0], name)
		}
	}
}

func TestNothingIgnoredMeansNoNotice(t *testing.T) {
	t.Parallel()
	var seen notices
	options := opencodeOptions(newOpener(), &fakeWaker{})
	options.Notify = seen.add
	h := start(t, &fakeHub{}, options)
	h.initialize("opencode")
	h.stop()
	if len(seen.all()) != 0 {
		t.Fatalf("unexpected notices %q", seen.all())
	}
}

func TestTwoSessionsCallsAreAnsweredOutOfOrder(t *testing.T) {
	t.Parallel()
	o := newOpener()
	o.block[sessionAlpha] = make(chan struct{})
	h := start(t, &fakeHub{}, opencodeOptions(o, &fakeWaker{}))
	h.initialize("opencode")
	h.send(sessionCall(1, sessionAlpha, "landline_agents", `{}`))
	waitFor(t, "alpha's registration to begin", func() bool { return o.openCount() == 1 })
	h.send(sessionCall(2, sessionBravo, "landline_agents", `{}`))
	var first reply
	if err := json.Unmarshal([]byte(h.nextLine()), &first); err != nil {
		t.Fatal(err)
	}
	if string(first.ID) != "2" {
		t.Fatalf("bravo's call waited for alpha's slow registration: first reply was id %s", first.ID)
	}
	close(o.block[sessionAlpha])
	var second reply
	if err := json.Unmarshal([]byte(h.nextLine()), &second); err != nil {
		t.Fatal(err)
	}
	if string(second.ID) != "1" {
		t.Fatalf("second reply was id %s", second.ID)
	}
	h.stop()
}

func TestEveryReplyIsWrittenBeforeServeReturnsAtEndOfInput(t *testing.T) {
	t.Parallel()
	o := newOpener()
	o.block[sessionAlpha] = make(chan struct{})
	go func() {
		waitFor(t, "alpha's registration to begin", func() bool { return o.openCount() == 1 })
		close(o.block[sessionAlpha])
	}()
	var out syncBuf
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"clientInfo":{"name":"opencode"}}}`,
		sessionCall(1, sessionAlpha, "landline_agents", `{}`),
	}, "\n") + "\n"
	if err := ServeWith(strings.NewReader(input), &out, &fakeHub{}, opencodeOptions(o, &fakeWaker{})); err != nil {
		t.Fatal(err)
	}
	if lines := out.lines(); len(lines) != 2 {
		t.Fatalf("want the initialize reply and the call's reply, got %q", lines)
	}
}

func TestAnotherClientSeesNoChangeEvenWithOpencodeWiring(t *testing.T) {
	t.Parallel()
	o := newOpener()
	hub := &fakeHub{}
	h := start(t, hub, opencodeOptions(o, &fakeWaker{}))
	h.initialize("claude-code")
	text, isError := h.callText(1, "", "landline_register", `{"model":"m"}`)
	if isError || !strings.Contains(text, "you are") {
		t.Fatalf("got %q, error %v", text, isError)
	}
	if len(hub.attached) != 1 || o.openCount() != 0 {
		t.Fatalf("a client other than opencode used the opencode mode: attached %d, opened %d", len(hub.attached), o.openCount())
	}
	h.stop()
}

func TestWithNoOpenerOpencodeIsServedLikeAnyOtherClient(t *testing.T) {
	t.Parallel()
	hub := &fakeHub{}
	h := start(t, hub, Options{})
	h.initialize("opencode")
	text, isError := h.callText(1, "", "landline_register", `{"model":"m"}`)
	if isError || !strings.Contains(text, "you are") || len(hub.attached) != 1 {
		t.Fatalf("got %q, error %v", text, isError)
	}
	h.stop()
}
