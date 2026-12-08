package acceptance

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const queryInstance = "rex-1"

func queryAgainst(t *testing.T, reply string, args ...string) (binResult, *fakeNavigator) {
	t.Helper()
	w := newQueryRig(t)
	fake := serveFake(t, w.home, queryInstance, answerWith(reply))
	return w.query(queryInstance, args...), fake
}

func TestEachReplyStatusMapsToItsExitCodeAndTheDefaultOutputIsTheBareIdOnlyForSelected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status string
		code   int
		stdout string
	}{
		{"selected", 0, "a3f9\n"},
		{"none", 3, ""},
		{"gone", 4, ""},
		{"changed", 4, ""},
		{"stale", 4, ""},
	}
	for _, c := range cases {
		result, fake := queryAgainst(t, replyLine(queryInstance, c.status, nil))
		if result.code != c.code || result.stdout != c.stdout {
			t.Errorf("%s: %+v", c.status, result)
		}
		if c.code != 0 && !oneLine(result.stderr) {
			t.Errorf("%s: standard error is %q, not a one line reason", c.status, result.stderr)
		}
		if c.code == 0 && result.stderr != "" {
			t.Errorf("%s: standard error is %q", c.status, result.stderr)
		}
		if got := fake.seenRequests(); len(got) != 1 || got[0] != "selection\n" {
			t.Errorf("%s: the command sent %q instead of one line, selection", c.status, got)
		}
	}
}

func TestJSONPrintsTheReplyObjectOnEveryAnswerWithTheSameExitCodeAndAReasonOnStandardErrorForNonZero(t *testing.T) {
	t.Parallel()
	for status, code := range map[string]int{"selected": 0, "none": 3, "gone": 4, "changed": 4, "stale": 4} {
		sent := replyLine(queryInstance, status, map[string]any{"filter": "landline"})
		result, _ := queryAgainst(t, sent, "--json")
		var printed, original map[string]any
		if err := json.Unmarshal([]byte(result.stdout), &printed); err != nil {
			t.Errorf("%s: stdout %q: %v", status, result.stdout, err)
			continue
		}
		json.Unmarshal([]byte(sent), &original)
		if result.code != code || printed["status"] != status || printed["identity"] != original["identity"] || printed["filter"] != "landline" {
			t.Errorf("%s: %+v", status, result)
		}
		if strings.Count(result.stdout, "\n") != 1 {
			t.Errorf("%s: stdout is not one line: %q", status, result.stdout)
		}
		if code != 0 && !oneLine(result.stderr) {
			t.Errorf("%s: standard error %q", status, result.stderr)
		}
	}
}

func TestAnIdOfOneToThirtyTwoLowerCaseLettersDigitsDashesAndUnderscoresIsAccepted(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"a", "a-b_c9", strings.Repeat("z", 32), "0"} {
		result, _ := queryAgainst(t, replyLine(queryInstance, "selected", map[string]any{"id": id}))
		if result.code != 0 || result.stdout != id+"\n" {
			t.Errorf("%q: %+v", id, result)
		}
	}
}

func TestAnIdThatTheDeliveryProtocolDoesNotAllowGivesExitOneWithEmptyStandardOutputInBothModes(t *testing.T) {
	t.Parallel()
	for name, id := range map[string]any{
		"upper case": "A3F9", "empty": "", "33 characters": strings.Repeat("z", 33), "a space": "a b",
		"a slash": "a/b", "an escape": "a\x1b[31m", "a number": 7, "a newline": "a\nb", "a dot": "a.b",
	} {
		for _, args := range [][]string{nil, {"--json"}} {
			result, _ := queryAgainst(t, replyLine(queryInstance, "selected", map[string]any{"id": id}), args...)
			if result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
				t.Errorf("%s %v: %+v", name, args, result)
			}
		}
	}
}

func TestAReplyThatBreaksTheParsingRulesGivesExitOneWithEmptyStandardOutputInBothModes(t *testing.T) {
	t.Parallel()
	good := replyLine(queryInstance, "selected", nil)
	cases := map[string]string{
		"no newline":                strings.TrimSuffix(good, "\n"),
		"bytes after the newline":   good + "x",
		"a second line":             good + good,
		"not JSON":                  "selected\n",
		"a JSON array":              "[1]\n",
		"a JSON string":             "\"selected\"\n",
		"an unknown status":         replyLine(queryInstance, "maybe", nil),
		"no status":                 replyLine(queryInstance, "selected", map[string]any{"status": nil}),
		"selected without an id":    replyLine(queryInstance, "selected", map[string]any{"id": nil}),
		"gone without an id":        replyLine(queryInstance, "gone", map[string]any{"id": nil}),
		"changed without an id":     replyLine(queryInstance, "changed", map[string]any{"id": nil}),
		"stale without an id":       replyLine(queryInstance, "stale", map[string]any{"id": nil}),
		"the unknown request error": "{\"error\":\"unknown request\"}\n",
		"an empty line":             "\n",
		"no instance":               replyLine(queryInstance, "selected", map[string]any{"instance": nil}),
		"a numeric status":          replyLine(queryInstance, "selected", map[string]any{"status": 7}),
		"another instance":          replyLine("rex-2", "selected", nil),
		"a status in upper case":    replyLine(queryInstance, "SELECTED", nil),
		"over 64 KiB":               replyLine(queryInstance, "selected", map[string]any{"project": strings.Repeat("p", 70000)}),
	}
	for name, reply := range cases {
		for _, args := range [][]string{nil, {"--json"}} {
			result, _ := queryAgainst(t, reply, args...)
			if result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
				t.Errorf("%s %v: %+v", name, args, result)
			}
		}
	}
}

func TestANoneReplyWithNoIdIsExitThreeAndALargeButAllowedReplyIsAccepted(t *testing.T) {
	t.Parallel()
	result, _ := queryAgainst(t, replyLine(queryInstance, "none", nil))
	if result.code != 3 || result.stdout != "" {
		t.Errorf("none: %+v", result)
	}
	big := replyLine(queryInstance, "selected", map[string]any{"project": strings.Repeat("p", 4000)})
	result, _ = queryAgainst(t, big)
	if result.code != 0 || result.stdout != "a3f9\n" {
		t.Errorf("a 4 KB reply: %+v", result)
	}
	nearLimit := replyLine(queryInstance, "selected", map[string]any{"project": strings.Repeat("p", 60000)})
	result, _ = queryAgainst(t, nearLimit)
	if result.code != 0 || result.stdout != "a3f9\n" {
		t.Errorf("a 60000 byte reply: %+v", result)
	}
}

func TestAConnectionThatCloseswithNoBytesGivesExitOneAndAReasonWithNoStandardOutput(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"--json"}} {
		w := newQueryRig(t)
		serveFake(t, w.home, queryInstance, func(string, net.Conn) {})
		result := w.query(queryInstance, args...)
		if result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
			t.Errorf("%v: %+v", args, result)
		}
	}
}

func TestAReplyThatNeverComesEndsInExitOneWithATimeoutMessageAfterTwoSeconds(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]func(string, net.Conn){
		"silent":       func(_ string, conn net.Conn) { time.Sleep(6 * time.Second) },
		"half a reply": func(_ string, conn net.Conn) { conn.Write([]byte(`{"status":"sele`)); time.Sleep(6 * time.Second) },
		"no final break": func(_ string, conn net.Conn) {
			conn.Write([]byte(replyLine(queryInstance, "selected", nil)[:40]))
			time.Sleep(6 * time.Second)
		},
	} {
		w := newQueryRig(t)
		serveFake(t, w.home, queryInstance, answer)
		result, took := timedQuery(t, w.bin, w.env, "selection", "--instance", queryInstance, "--json")
		if result.code != 1 || result.stdout != "" || !oneLine(result.stderr) || !strings.Contains(strings.ToLower(result.stderr), "time") {
			t.Errorf("%s: %+v", name, result)
		}
		if took < 1800*time.Millisecond || took > 5*time.Second {
			t.Errorf("%s: the command took %s, not about 2 seconds", name, took)
		}
	}
}

func TestAMissingFolderOrSocketGivesExitFiveAndTheQueryNeverCreatesTheFolder(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	for _, args := range [][]string{nil, {"--json"}} {
		result := w.query(queryInstance, args...)
		if result.code != 5 || result.stdout != "" || !oneLine(result.stderr) {
			t.Errorf("no folder %v: %+v", args, result)
		}
	}
	nothingCreatedUnder(t, w.home)
	folder := prepareFolder(t, w.home)
	if result := w.query(queryInstance); result.code != 5 || result.stdout != "" || !oneLine(result.stderr) {
		t.Errorf("no socket: %+v", result)
	}
	if got := namesIn(t, folder); len(got) != 0 {
		t.Errorf("the query created %v in the folder", got)
	}
}

func TestARefusedConnectWaitsAboutOneHundredMillisecondsTriesOnceMoreAnswers5AndLeavesTheStaleSocketAlone(t *testing.T) {
	w := newQueryRig(t)
	path := leaveStaleSocket(t, w.home, queryInstance)
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	result, took := timedQuery(t, w.bin, w.env, "selection", "--instance", queryInstance)
	if result.code != 5 || result.stdout != "" || !oneLine(result.stderr) {
		t.Fatalf("%+v", result)
	}
	if took < 100*time.Millisecond || took > 3*time.Second {
		t.Errorf("the command took %s, so it did not wait 100 ms for one retry and stop", took)
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Errorf("the query changed the stale socket: %v", err)
	}
}

func TestTheRetryAfterARefusedConnectReachesANavigatorThatAppearsInsideTheDelay(t *testing.T) {
	w := newQueryRig(t)
	path := leaveStaleSocket(t, w.home, queryInstance)
	requireTempHome(t, w.env)
	type outcome struct {
		result binResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := captureBin(w.bin, w.env, "selection", "--instance", queryInstance)
		done <- outcome{result, err}
	}()
	time.Sleep(50 * time.Millisecond)
	replacement := path + ".next"
	listener := listenAt(t, replacement)
	defer listener.Close()
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		one := make([]byte, 64)
		conn.Read(one)
		conn.Write([]byte(replyLine(queryInstance, "selected", map[string]any{"id": "retried"})))
	}()
	finished := <-done
	if finished.err != nil {
		t.Fatal(finished.err)
	}
	if finished.result.code != 0 || finished.result.stdout != "retried\n" {
		t.Errorf("%+v", finished.result)
	}
}

func TestAnUnsafeFolderGivesExitOneForTheQueryAndIsLeftAsItWas(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	folder := prepareFolder(t, w.home)
	if err := os.Chmod(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	result := w.query(queryInstance, "--json")
	if result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
		t.Errorf("mode 0755: %+v", result)
	}
	if info, _ := os.Lstat(folder); info.Mode().Perm() != 0o755 {
		t.Errorf("the query changed the mode to %v", info.Mode().Perm())
	}
	os.Chmod(folder, 0o700)
	real := filepath.Join(w.home, "elsewhere")
	os.Rename(folder, real)
	if err := os.Symlink(real, folder); err != nil {
		t.Fatal(err)
	}
	result = w.query(queryInstance)
	if result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
		t.Errorf("a symlink folder: %+v", result)
	}
	if info, err := os.Lstat(folder); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the query replaced the symlink: %v", err)
	}
}

func TestARegularFileOrASymlinkAtTheSocketPathGivesExitOneForTheQueryAndIsLeftAlone(t *testing.T) {
	t.Parallel()
	w := newQueryRig(t)
	folder := prepareFolder(t, w.home)
	path := socketOf(w.home, queryInstance)
	if err := os.WriteFile(path, []byte("not a socket"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := w.query(queryInstance); result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
		t.Errorf("a regular file: %+v", result)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "not a socket" {
		t.Errorf("the file changed: %q %v", raw, err)
	}
	os.Remove(path)
	other := filepath.Join(folder, "real.sock")
	serveFake(t, w.home, "real", answerWith(replyLine(queryInstance, "selected", nil)))
	os.Rename(socketOf(w.home, "real"), other)
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if result := w.query(queryInstance); result.code != 1 || result.stdout != "" || !oneLine(result.stderr) {
		t.Errorf("a symlink to a socket: %+v", result)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the query replaced the symlink: %v", err)
	}
}
