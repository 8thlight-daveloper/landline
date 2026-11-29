package acceptance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type bridgeProcess struct {
	*mcpProcess
}

func (w *world) startBridge(dir string, extraEnv ...string) *bridgeProcess {
	w.t.Helper()
	env := append(append([]string{}, w.env...), "LANDLINE_BRIDGE_DELIVERY_LIMIT=3s")
	env = append(env, extraEnv...)
	return &bridgeProcess{w.startMCPWith(env, dir)}
}

func (p *bridgeProcess) result(method, params string) map[string]any {
	p.t.Helper()
	reply := p.request(method, params)
	result, ok := reply["result"].(map[string]any)
	if !ok {
		p.t.Fatalf("%s: %v\nstderr:\n%s", method, reply, p.stderr.String())
	}
	return result
}

func (p *bridgeProcess) failure(method, params string) (float64, string) {
	p.t.Helper()
	reply := p.request(method, params)
	failure, ok := reply["error"].(map[string]any)
	if !ok {
		p.t.Fatalf("%s answered %v, want an error", method, reply)
	}
	code, _ := failure["code"].(float64)
	message, _ := failure["message"].(string)
	return code, message
}

func (p *bridgeProcess) hello(session, folder string) string {
	p.t.Helper()
	params, _ := json.Marshal(map[string]any{"bridge": 1, "harness": "pi", "session": session, "folder": folder, "model": "example-model"})
	result := p.result("landline/hello", string(params))
	id, _ := result["id"].(string)
	if id == "" {
		p.t.Fatalf("hello gave no id: %v", result)
	}
	return id
}

func (p *bridgeProcess) agent(id string) map[string]any {
	p.t.Helper()
	agents, _ := p.result("landline/agents", `{}`)["agents"].([]any)
	for _, each := range agents {
		entry := each.(map[string]any)
		if entry["id"] == id {
			return entry
		}
	}
	p.t.Fatalf("agent %s is not in the list %v", id, agents)
	return nil
}

type bridgeDelivery struct {
	ID   string            `json:"id"`
	Text string            `json:"text"`
	Meta map[string]string `json:"meta"`
}

func (p *bridgeProcess) nextDelivery() bridgeDelivery {
	p.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case line, open := <-p.lines:
			if !open {
				p.t.Fatalf("the process ended before a delivery. stderr:\n%s", p.stderr.String())
			}
			var note struct {
				Method string         `json:"method"`
				Params bridgeDelivery `json:"params"`
			}
			if json.Unmarshal([]byte(line), &note) == nil && note.Method == "landline/delivery" {
				return note.Params
			}
		case <-deadline:
			p.t.Fatalf("no landline/delivery arrived. stderr:\n%s", p.stderr.String())
		}
	}
}

func TestDescribeGivesAPluginTheThreeToolsBeforeHello(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())

	result := p.result("landline/describe", `{}`)

	tools, _ := result["tools"].([]any)
	var names []string
	for _, tool := range tools {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "landline_send,landline_agents,landline_status" {
		t.Fatalf("tools = %v", names)
	}
	if text, _ := result["instructions"].(string); !strings.Contains(text, "landline_send") {
		t.Fatalf("instructions do not name the tools: %q", text)
	}
}

func TestTheToolCallsWaitForHello(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())

	for _, call := range []struct{ method, params string }{
		{"landline/send", `{"to":"alpha","body":"hi"}`},
		{"landline/agents", `{}`},
		{"landline/status", `{"task":"x"}`},
		{"landline/report", `{"id":"d-1","ok":true}`},
	} {
		code, message := p.failure(call.method, call.params)
		if code != -32002 || message != "this session has not reached the Landline switchboard yet" {
			t.Errorf("%s before hello: %v %q", call.method, code, message)
		}
	}
}

func TestANewerPluginIsToldToRunSetupAgain(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())

	code, message := p.failure("landline/hello", `{"bridge":2,"harness":"pi","session":"s-7f3a","from_the_future":true}`)

	if code != -32005 || !strings.Contains(message, "landline setup") {
		t.Fatalf("hello with bridge 2: %v %q", code, message)
	}
}

func TestAPluginSessionRegistersAtHelloWithItsClaimsAndOnlyTheFoldersBaseName(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())
	folder := filepath.Join(t.TempDir(), "app-folder")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	id := p.hello("s-7f3a", folder)

	entry := p.agent(id)
	if entry["harness"] != "pi" || entry["session"] != "s-7f3a" || entry["model"] != "example-model" || entry["folder"] != "app-folder" {
		t.Fatalf("agent entry: %v", entry)
	}
	raw, _ := json.Marshal(p.result("landline/agents", `{}`))
	if strings.Contains(string(raw), folder) {
		t.Fatalf("the full folder path reached the switchboard: %s", raw)
	}
	w.waitState(id, "connected")
}

func TestAPluginSendsToAnAgentThatGetsItWithThePluginAsSender(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("bravo")
	stream := w.openStream("bravo", true)
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())

	result := p.result("landline/send", `{"to":"bravo","body":"Thanks, merging now.","thread":"deploy","kind":"task"}`)

	if recipients, _ := result["recipients"].([]any); len(recipients) != 1 || recipients[0] != "bravo" {
		t.Fatalf("send result: %v", result)
	}
	d := stream.next(t)
	if !strings.HasPrefix(d.Text, marker+"\nfrom: "+id) || !strings.Contains(d.Text, "Thanks, merging now.") || !strings.Contains(d.Text, "thread: deploy") || !strings.Contains(d.Text, "kind: task") {
		t.Fatalf("bravo got:\n%s", d.Text)
	}
}

func TestASendTheSwitchboardRefusesIsMinus32003WithItsText(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("bravo")
	p := w.startBridge(t.TempDir())
	p.hello("s-7f3a", t.TempDir())

	code, message := p.failure("landline/send", `{"to":"bravo","body":"hello"}`)

	if code != -32003 || message != noVersionText("bravo")+" (409)" {
		t.Fatalf("send to a disconnected agent: %v %q", code, message)
	}
}

func TestStatusSetsAndClearsTheTask(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())

	set := p.result("landline/status", `{"task":"reviewing the bridge"}`)
	if set["task"] != "reviewing the bridge" || set["task_at"] == nil || set["task_at"] == "" {
		t.Fatalf("status result: %v", set)
	}
	if entry := p.agent(id); entry["task"] != "reviewing the bridge" {
		t.Fatalf("agent entry after status: %v", entry)
	}
	p.result("landline/status", `{"task":""}`)
	if entry := p.agent(id); entry["task"] != nil {
		t.Fatalf("agent entry after clearing: %v", entry)
	}
}

func TestAMessageReachesAPluginOnceWithTheMarkerFirstAndTheSendAnswersAfterItsReport(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())
	answered := make(chan sendAnswer, 1)

	go func() { answered <- w.trySend(w.token("alpha"), id, "The build is green.") }()
	d := p.nextDelivery()

	if !strings.HasPrefix(d.Text, marker+"\nfrom: alpha") || !strings.HasSuffix(d.Text, "The build is green.") {
		t.Fatalf("delivery text:\n%s", d.Text)
	}
	if d.Meta["from"] != "alpha" || d.Meta["kind"] != "chat" || d.Meta["id"] == "" || !strings.Contains(d.Text, "id: "+d.Meta["id"]) {
		t.Fatalf("delivery meta: %v", d.Meta)
	}
	select {
	case got := <-answered:
		t.Fatalf("the send answered before the plugin reported: %+v", got)
	case <-time.After(400 * time.Millisecond):
	}
	p.result("landline/report", `{"id":"`+d.ID+`","ok":true}`)
	if got := <-answered; got.err != nil || got.status != 200 {
		t.Fatalf("after the report: %+v", got)
	}
	if code, _ := p.failure("landline/report", `{"id":"`+d.ID+`","ok":true}`); code != -32006 {
		t.Fatalf("a second report: %v", code)
	}
}

func TestAFailureThePluginReportsReachesTheSender(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())
	answered := make(chan sendAnswer, 1)

	go func() { answered <- w.trySend(w.token("alpha"), id, "hello") }()
	d := p.nextDelivery()
	p.result("landline/report", `{"id":"`+d.ID+`","ok":false,"error":"pi is shutting down"}`)

	if got := <-answered; got.err != nil || got.status != 502 || !strings.Contains(got.body, "pi is shutting down") {
		t.Fatalf("after a failure report: %+v", got)
	}
}

func TestADeliveryThePluginNeverReportsFailsAfterTheLimitAndALateReportIsRefusedAndFreesTheNext(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())
	answered := make(chan sendAnswer, 1)

	go func() { answered <- w.trySend(w.token("alpha"), id, "first") }()
	first := p.nextDelivery()

	select {
	case got := <-answered:
		if got.status != 502 || !strings.Contains(got.body, "the plugin did not report the delivery, and it may still arrive") {
			t.Fatalf("after the limit: %+v", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("the send did not answer after the 3 second limit")
	}
	if code, _ := p.failure("landline/report", `{"id":"`+first.ID+`","ok":true}`); code != -32006 {
		t.Fatalf("a late report: %v", code)
	}
	go func() { answered <- w.trySend(w.token("alpha"), id, "second") }()
	second := p.nextDelivery()
	if !strings.HasSuffix(second.Text, "second") {
		t.Fatalf("the next delivery: %q", second.Text)
	}
	p.result("landline/report", `{"id":"`+second.ID+`","ok":true}`)
	if got := <-answered; got.status != 200 {
		t.Fatalf("the next send: %+v", got)
	}
}

func TestClosingStandardInputReportsAHeldDeliveryAndExitsCleanly(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())
	answered := make(chan sendAnswer, 1)
	go func() { answered <- w.trySend(w.token("alpha"), id, "hello") }()
	p.nextDelivery()

	p.stdin.Close()

	exited := make(chan error, 1)
	go func() { exited <- p.cmd.Wait() }()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("the process exited with %v. stderr:\n%s", err, p.stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the process did not exit after its input closed. stderr:\n%s", p.stderr.String())
	}
	if got := <-answered; got.status != 502 || !strings.Contains(got.body, "the session ended") {
		t.Fatalf("the sender of a held delivery got %+v", got)
	}
	w.waitState(id, "disconnected")
}

func TestAnMCPRequestAfterTheBridgeWasPickedIsNotFound(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())
	p.result("landline/describe", `{}`)

	if code, _ := p.failure("tools/list", `{}`); code != -32601 {
		t.Fatalf("tools/list after the bridge was picked: %v", code)
	}
}
