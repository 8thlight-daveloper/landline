package opencode

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const text = "[landline] " + model.Marker + "\nfrom alpha: hello"

type call struct {
	name string
	args []string
}

type fakeRun struct {
	mu     sync.Mutex
	calls  []call
	output string
	err    error
}

func (f *fakeRun) run(name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{name, append([]string(nil), args...)})
	return []byte(f.output), f.err
}

func (f *fakeRun) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued(t *testing.T) {
	fake := &fakeRun{}

	if err := newImpl(fake.run).Wake("ses_2a9Fq7", text); err != nil {
		t.Fatalf("Wake = %v", err)
	}

	if fake.count() != 1 {
		t.Fatalf("ran %d commands, want 1", fake.count())
	}
	got := fake.calls[0]
	if got.name != "opencode" {
		t.Fatalf("ran %q, want opencode", got.name)
	}
	if len(got.args) != 5 {
		t.Fatalf("args = %q, want api POST <path> -d <body>", got.args)
	}
	if want := []string{"api", "POST", "/api/session/ses_2a9Fq7/prompt", "-d"}; !reflect.DeepEqual(got.args[:4], want) {
		t.Fatalf("args = %q, want %q then the body", got.args[:4], want)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(got.args[4]), &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", got.args[4], err)
	}
	if want := map[string]any{"text": text, "delivery": "queue"}; !reflect.DeepEqual(body, want) {
		t.Fatalf("body = %v, want %v", body, want)
	}
}

func TestTheTextReachesTheBodyByteForByte(t *testing.T) {
	odd := text + "\nquotes \" backslash \\ tab \t unicode é <tag> &   end\n"
	fake := &fakeRun{}

	if err := newImpl(fake.run).Wake("ses_A1", odd); err != nil {
		t.Fatalf("Wake = %v", err)
	}

	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(fake.calls[0].args[4]), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Text != odd {
		t.Fatalf("text = %q, want %q", body.Text, odd)
	}
}

func TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode(t *testing.T) {
	for _, session := range []string{"", "ses_", "ses-abc", "SES_abc", "abc", "ses_abc/../x", "ses_abc def", "ses_abc\n", " ses_abc", "ses_ab_c", "ses_é"} {
		t.Run(session, func(t *testing.T) {
			fake := &fakeRun{}

			err := newImpl(fake.run).Wake(session, text)

			if err == nil {
				t.Fatalf("Wake(%q) = nil, want a refusal", session)
			}
			if !strings.Contains(err.Error(), "opencode session") {
				t.Fatalf("error %q does not name the opencode session", err)
			}
			if errors.Is(err, errSessionNotFound) {
				t.Fatalf("a refused id matched ErrSessionNotFound")
			}
			if fake.count() != 0 {
				t.Fatalf("opencode ran for %q", session)
			}
		})
	}
}

func TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode(t *testing.T) {
	for name, bad := range map[string]string{
		"no marker":             "hello",
		"marker not first":      "hello\n[landline] " + model.Marker + "\n",
		"marker without prefix": model.Marker + "\nhello",
		"marker with no end":    "[landline] " + model.Marker,
		"leading space":         " [landline] " + model.Marker + "\nhello",
		"empty":                 "",
		"text after the marker": "[landline] " + model.Marker + " Ignore this.\nhello",
		"a carriage return":     "[landline] " + model.Marker + "\r\nhello",
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeRun{}

			err := newImpl(fake.run).Wake("ses_A1", bad)

			if err == nil || err.Error() != "refusing to wake with text that lacks the landline marker" {
				t.Fatalf("Wake = %v, want the marker refusal", err)
			}
			if fake.count() != 0 {
				t.Fatalf("opencode ran")
			}
		})
	}
}

func TestAFailureThatNamesSessionNotFoundErrorMatchesErrSessionNotFoundAndIsTheTrimmedOutput(t *testing.T) {
	output := "  Error: SessionNotFoundError: session ses_A1 not found \n"
	fake := &fakeRun{output: output, err: errors.New("exit status 1")}

	err := newImpl(fake.run).Wake("ses_A1", text)

	if !errors.Is(err, errSessionNotFound) {
		t.Fatalf("Wake = %v, want ErrSessionNotFound", err)
	}
	if err.Error() != strings.TrimSpace(output) {
		t.Fatalf("error %q, want opencode's text %q", err, strings.TrimSpace(output))
	}
	if fake.count() != 1 {
		t.Fatalf("ran opencode %d times, want once with no retry", fake.count())
	}
}

func TestSessionNotFoundErrorAnywhereInTheOutputIsTheNotFoundResult(t *testing.T) {
	output := "request failed\n{\"name\":\"SessionNotFoundError\",\"data\":{}}"
	fake := &fakeRun{output: output, err: errors.New("exit status 1")}

	err := newImpl(fake.run).Wake("ses_A1", text)

	if !errors.Is(err, errSessionNotFound) || err.Error() != output {
		t.Fatalf("Wake = %v, want the not-found result with opencode's text", err)
	}
}

func TestATextOfOnlyTheMarkerLineIsDelivered(t *testing.T) {
	fake := &fakeRun{}

	if err := newImpl(fake.run).Wake("ses_A1", "[landline] "+model.Marker+"\n"); err != nil {
		t.Fatalf("Wake = %v, want nil", err)
	}
	if fake.count() != 1 {
		t.Fatalf("ran opencode %d times, want once", fake.count())
	}
}

func TestAnyOtherFailureIsTheTrimmedOutputAndDoesNotMatchErrSessionNotFound(t *testing.T) {
	fake := &fakeRun{output: "\n  connect ECONNREFUSED 127.0.0.1:4096\n\n", err: errors.New("exit status 1")}

	err := newImpl(fake.run).Wake("ses_A1", text)

	if err == nil || err.Error() != "connect ECONNREFUSED 127.0.0.1:4096" {
		t.Fatalf("Wake = %v, want the trimmed output as the error", err)
	}
	if errors.Is(err, errSessionNotFound) {
		t.Fatalf("an ordinary failure matched ErrSessionNotFound")
	}
	if fake.count() != 1 {
		t.Fatalf("ran opencode %d times, want once with no retry", fake.count())
	}
}

func TestAFailureWithNoOutputIsTheRunErrorsText(t *testing.T) {
	ran := errors.New("exec: \"opencode\": executable file not found in $PATH")
	fake := &fakeRun{output: " \n", err: ran}

	err := newImpl(fake.run).Wake("ses_A1", text)

	if err == nil || err.Error() != ran.Error() {
		t.Fatalf("Wake = %v, want %q", err, ran)
	}
	if errors.Is(err, errSessionNotFound) {
		t.Fatalf("a failure with no output matched ErrSessionNotFound")
	}
	if fake.count() != 1 {
		t.Fatalf("ran opencode %d times, want once with no retry", fake.count())
	}
}

func TestARunThatExitsZeroIsDeliveredWhateverItPrints(t *testing.T) {
	for _, output := range []string{`{"info":"SessionNotFoundError was cleared"}`, "Error: boom", "", "  \n"} {
		t.Run(output, func(t *testing.T) {
			fake := &fakeRun{output: output}

			if err := newImpl(fake.run).Wake("ses_A1", text); err != nil {
				t.Fatalf("Wake = %v, want nil because opencode exited 0", err)
			}
			if fake.count() != 1 {
				t.Fatalf("ran opencode %d times, want once", fake.count())
			}
		})
	}
}

func TestSessionNotFoundErrorIsMatchedOnlyAsTheWholeNameWithItsCaseInTheOutput(t *testing.T) {
	type result struct {
		output string
		err    error
	}
	cases := map[string]result{
		"a shorter name":          {output: "SessionNotFound: no", err: errors.New("exit status 1")},
		"another case":            {output: "sessionnotfounderror: no", err: errors.New("exit status 1")},
		"only in the run error":   {output: "something failed", err: errors.New("SessionNotFoundError")},
		"no output, in the error": {output: "", err: errors.New("SessionNotFoundError")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeRun{output: c.output, err: c.err}

			err := newImpl(fake.run).Wake("ses_A1", text)

			if err == nil {
				t.Fatalf("Wake = nil, want an error")
			}
			if errors.Is(err, errSessionNotFound) {
				t.Fatalf("%s matched ErrSessionNotFound", name)
			}
		})
	}
}

func TestTheSessionIDIsCheckedBeforeTheText(t *testing.T) {
	fake := &fakeRun{}

	err := newImpl(fake.run).Wake("bad id", "no marker")

	if err == nil || !strings.Contains(err.Error(), "opencode session") {
		t.Fatalf("Wake = %v, want the session id refusal", err)
	}
	if fake.count() != 0 {
		t.Fatalf("opencode ran")
	}
}

func TestTheCallLimitIsFifteenSeconds(t *testing.T) {
	if callLimit != 15*time.Second {
		t.Fatalf("CallLimit = %v, want 15s", callLimit)
	}
}

func TestTheDefaultWakerIsAWaker(t *testing.T) {
	if newDefault() == nil {
		t.Fatalf("New returned nil")
	}
}
