package acceptance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeOpencode = `#!/bin/sh
printf '%s\0' "$@" >> "$HOME/opencode-calls"
printf '\n' >> "$HOME/opencode-calls"
if [ -e "$HOME/opencode-forgot" ]; then
  echo 'Error: SessionNotFoundError: session not found' >&2
  exit 1
fi
exit 0
`

func (w *world) startOpencodeMCP() *mcpProcess {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.bindir, "opencode"), []byte(fakeOpencode), 0o755); err != nil {
		w.t.Fatal(err)
	}
	p := w.startMCP(w.t.TempDir())
	p.handshake("opencode", "2.2.6")
	return p
}

func (p *mcpProcess) toolFor(session, name, arguments string) (string, bool) {
	p.t.Helper()
	params := `{"name":"` + name + `","arguments":` + arguments
	if session != "" {
		params += `,"_meta":{"ai.opencode/sessionID":"` + session + `"}`
	}
	reply := p.request("tools/call", params+"}")
	result, _ := reply["result"].(map[string]any)
	if result == nil {
		p.t.Fatalf("%s: %v", name, reply)
	}
	isError, _ := result["isError"].(bool)
	content := result["content"].([]any)
	return content[0].(map[string]any)["text"].(string), isError
}

func (w *world) agentForSession(session string) map[string]any {
	w.t.Helper()
	_, body := w.request("GET", "/v1/agents", w.token("alpha"), nil, nil)
	var agents []map[string]any
	if err := json.Unmarshal([]byte(body), &agents); err != nil {
		w.t.Fatalf("agents: %v: %s", err, body)
	}
	for _, agent := range agents {
		if agent["session"] == session {
			return agent
		}
	}
	w.t.Fatalf("no agent for opencode session %s in %s", session, body)
	return nil
}

func (w *world) opencodeCalls() [][]string {
	raw, _ := os.ReadFile(filepath.Join(w.config, "opencode-calls"))
	var calls [][]string
	for _, line := range strings.Split(string(raw), "\x00\n") {
		if line != "" {
			calls = append(calls, strings.Split(line, "\x00"))
		}
	}
	return calls
}

func TestEachOpencodeSessionGetsItsOwnAgentOnItsFirstToolCall(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startOpencodeMCP()

	p.toolFor("ses_A1", "landline_register", `{"model":"example-model"}`)
	p.toolFor("ses_B2", "landline_register", `{"model":"example-model"}`)

	first, second := w.agentForSession("ses_A1"), w.agentForSession("ses_B2")
	if first["id"] == second["id"] || first["harness"] != "opencode" || second["harness"] != "opencode" {
		t.Fatalf("agents: %v and %v", first, second)
	}
	w.waitState(first["id"].(string), "connected")
	w.waitState(second["id"].(string), "connected")
}

func TestAToolCallThatNamesNoOpencodeSessionIsRefused(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startOpencodeMCP()

	text, isError := p.toolFor("", "landline_agents", `{}`)

	if !isError || !strings.Contains(text, "this call names no opencode session") {
		t.Fatalf("a call with no session: %v %q", isError, text)
	}
}

func TestAMessageToAnOpencodeSessionIsQueuedThroughOpencodeAPI(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startOpencodeMCP()
	p.toolFor("ses_A1", "landline_register", `{"model":"example-model"}`)
	id := w.agentForSession("ses_A1")["id"].(string)
	w.waitState(id, "connected")

	got := w.trySend(w.token("alpha"), id, "The build is green.")

	if got.err != nil || got.status != 200 {
		t.Fatalf("send: %+v", got)
	}
	calls := w.opencodeCalls()
	if len(calls) != 1 || len(calls[0]) != 5 || strings.Join(calls[0][:4], " ") != "api POST /api/session/ses_A1/prompt -d" {
		t.Fatalf("opencode calls: %q", calls)
	}
	var body struct {
		Text     string `json:"text"`
		Delivery string `json:"delivery"`
	}
	if err := json.Unmarshal([]byte(calls[0][4]), &body); err != nil || body.Delivery != "queue" || !strings.HasPrefix(body.Text, marker+"\nfrom: alpha") || !strings.Contains(body.Text, "The build is green.") {
		t.Fatalf("body: %q", calls[0][4])
	}
}

func TestASessionOpencodeNoLongerHoldsFailsTheDeliveryAndDisconnectsItsAgent(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startOpencodeMCP()
	p.toolFor("ses_A1", "landline_register", `{"model":"example-model"}`)
	id := w.agentForSession("ses_A1")["id"].(string)
	w.waitState(id, "connected")
	if err := os.WriteFile(filepath.Join(w.config, "opencode-forgot"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	got := w.trySend(w.token("alpha"), id, "hello")

	if got.status != 502 || !strings.Contains(got.body, "SessionNotFoundError") {
		t.Fatalf("send to a forgotten session: %+v", got)
	}
	w.waitState(id, "disconnected")
}
