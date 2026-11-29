package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type outcome struct {
	status int
	out    string
	errOut string
}

func start(t *testing.T, input string, settings map[string]string, args ...string) outcome {
	t.Helper()
	var out, errOut bytes.Buffer
	status := process{
		args: args, in: strings.NewReader(input), out: &out, errOut: &errOut,
		getenv:    func(key string) string { return settings[key] },
		configDir: t.TempDir(), home: t.TempDir(), host: "mac",
	}.run()
	return outcome{status, out.String(), errOut.String()}
}

func startAs(t *testing.T, input string, args ...string) outcome {
	t.Helper()
	configDir := t.TempDir()
	session, _ := json.Marshal(map[string]string{"url": "http://127.0.0.1:1", "token": "tok"})
	if err := os.WriteFile(filepath.Join(configDir, "session-alpha.json"), session, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	status := process{
		args: args, in: strings.NewReader(input), out: &out, errOut: &errOut,
		getenv:    func(key string) string { return map[string]string{"LANDLINE_AS": "alpha"}[key] },
		configDir: configDir, home: t.TempDir(), host: "mac",
	}.run()
	return outcome{status, out.String(), errOut.String()}
}

func answerOf(t *testing.T, line string) map[string]any {
	t.Helper()
	var answer map[string]any
	if err := json.Unmarshal([]byte(line), &answer); err != nil {
		t.Fatalf("not JSON: %q", line)
	}
	return answer
}

func TestAnMCPInitializeIsAnsweredAsBefore(t *testing.T) {
	got := start(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`+"\n", nil)
	answer := answerOf(t, strings.TrimSpace(got.out))
	result, _ := answer["result"].(map[string]any)
	info, _ := result["serverInfo"].(map[string]any)
	if got.status != 0 || info["name"] != "landline" || result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("status %d, out %q", got.status, got.out)
	}
}

func TestAPingBeforeAnMCPRequestIsAnsweredAndTheRequestStillGetsItsAnswer(t *testing.T) {
	got := start(t, `{"jsonrpc":"2.0","id":7,"method":"ping"}`+"\n"+`{"jsonrpc":"2.0","id":8,"method":"tools/list"}`+"\n", nil)
	lines := strings.Split(strings.TrimSpace(got.out), "\n")
	if len(lines) != 2 || answerOf(t, lines[0])["id"] != float64(7) || answerOf(t, lines[1])["id"] != float64(8) {
		t.Fatalf("out %q", got.out)
	}
}

func TestALandlineDescribeReachesTheBridge(t *testing.T) {
	got := start(t, `{"jsonrpc":"2.0","id":1,"method":"landline/describe"}`+"\n", nil)
	answer := answerOf(t, strings.TrimSpace(got.out))
	result, _ := answer["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	if got.status != 0 || result["instructions"] == nil || len(tools) != 3 {
		t.Fatalf("status %d, out %q", got.status, got.out)
	}
}

func TestABridgeRequestUnderLandlineASIsRefused(t *testing.T) {
	got := startAs(t, `{"jsonrpc":"2.0","id":1,"method":"landline/describe"}`+"\n")
	failure, _ := answerOf(t, strings.TrimSpace(got.out))["error"].(map[string]any)
	if failure["code"] != float64(-32600) || failure["message"] != "--as and LANDLINE_AS do not apply to the bridge" {
		t.Fatalf("out %q", got.out)
	}
}

func TestABridgeRequestUnderTheAsFlagIsRefused(t *testing.T) {
	got := startAs(t, `{"jsonrpc":"2.0","id":1,"method":"landline/describe"}`+"\n", "--as", "alpha")
	failure, _ := answerOf(t, strings.TrimSpace(got.out))["error"].(map[string]any)
	if failure["code"] != float64(-32600) {
		t.Fatalf("out %q", got.out)
	}
}

func TestTheBridgeNamesEachIgnoredSettingOnStandardError(t *testing.T) {
	got := start(t, `{"jsonrpc":"2.0","id":1,"method":"landline/describe"}`+"\n",
		map[string]string{"LANDLINE_PROJECT": "x", "AI_AGENT": "y"}, "--channel", "--model", "m1")
	for _, name := range []string{"--channel", "--model", "LANDLINE_PROJECT", "AI_AGENT"} {
		if !strings.Contains(got.errOut, name) {
			t.Fatalf("standard error %q lacks %s", got.errOut, name)
		}
	}
}

func TestAnInvalidDeliveryLimitStopsTheBridgeAndNamesTheVariable(t *testing.T) {
	for _, raw := range []string{"soon", "-2s", "5"} {
		got := start(t, `{"jsonrpc":"2.0","id":1,"method":"landline/describe"}`+"\n", map[string]string{deliveryLimitVariable: raw})
		if got.status != 1 || !strings.Contains(got.errOut, deliveryLimitVariable) || got.out != "" {
			t.Fatalf("%q: status %d, out %q, standard error %q", raw, got.status, got.out, got.errOut)
		}
	}
}

func TestADeliveryLimitDoesNotAffectMCP(t *testing.T) {
	got := start(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n", map[string]string{deliveryLimitVariable: "soon"})
	if got.status != 0 || !strings.Contains(got.out, `"tools"`) {
		t.Fatalf("status %d, out %q", got.status, got.out)
	}
}

func TestAValidDeliveryLimitIsAccepted(t *testing.T) {
	got := start(t, `{"jsonrpc":"2.0","id":1,"method":"landline/describe"}`+"\n", map[string]string{deliveryLimitVariable: "2s"})
	if got.status != 0 || !strings.Contains(got.out, `"instructions"`) {
		t.Fatalf("status %d, out %q", got.status, got.out)
	}
}
