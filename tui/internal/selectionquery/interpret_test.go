package selectionquery

import (
	"strings"
	"testing"
)

func line(status, extra string) string {
	body := `{"status":"` + status + `","instance":"rex-1","filter":null,"server":"s"`
	if status != "none" {
		body += `,"id":"a3f9"`
	}
	return body + extra + "}\n"
}

func TestEachStatusMapsToItsExitCodeAndOnlySelectedPrintsTheBareId(t *testing.T) {
	cases := map[string]struct {
		exit   int
		stdout string
	}{"selected": {0, "a3f9\n"}, "none": {3, ""}, "gone": {4, ""}, "changed": {4, ""}, "stale": {4, ""}}
	for status, want := range cases {
		got := Interpret([]byte(line(status, "")), "rex-1", false)
		if got.Exit != want.exit || got.Stdout != want.stdout {
			t.Errorf("%s: %+v", status, got)
		}
		if (want.exit == 0) != (got.Reason == "") || strings.Contains(got.Reason, "\n") {
			t.Errorf("%s: reason %q", status, got.Reason)
		}
		asJSON := Interpret([]byte(line(status, "")), "rex-1", true)
		if asJSON.Exit != want.exit || asJSON.Stdout != line(status, "") {
			t.Errorf("%s json: %+v", status, asJSON)
		}
	}
}

func TestAReplyThatBreaksTheParsingRulesIsExitOneInBothModesWithNothingOnStandardOutput(t *testing.T) {
	good := line("selected", "")
	cases := map[string]string{
		"empty": "", "bare newline": "\n", "no newline": strings.TrimSuffix(good, "\n"), "bytes after": good + "x", "two lines": good + good,
		"not JSON": "selected\n", "array": "[1]\n", "string": "\"x\"\n", "unknown status": line("maybe", ""),
		"numeric status": `{"status":7,"instance":"rex-1","id":"a"}` + "\n", "upper case status": line("SELECTED", ""),
		"another instance": strings.Replace(good, "rex-1", "rex-2", 1), "no instance": `{"status":"selected","id":"a"}` + "\n",
		"unknown request": "{\"error\":\"unknown request\"}\n", "selected without id": `{"status":"selected","instance":"rex-1"}` + "\n",
		"gone without id": `{"status":"gone","instance":"rex-1"}` + "\n", "numeric id": `{"status":"selected","instance":"rex-1","id":7}` + "\n",
		"over the limit": line("selected", `,"project":"`+strings.Repeat("p", MaxReply)+`"`),
	}
	for name, data := range cases {
		for _, asJSON := range []bool{false, true} {
			got := Interpret([]byte(data), "rex-1", asJSON)
			if got.Exit != ExitError || got.Stdout != "" || got.Reason == "" || strings.Contains(got.Reason, "\n") {
				t.Errorf("%s json=%v: %+v", name, asJSON, got)
			}
		}
	}
}

func TestAnIdMustBeOneToThirtyTwoLowerCaseLettersDigitsDashesAndUnderscores(t *testing.T) {
	for _, id := range []string{"a", "a-b_c9", strings.Repeat("z", 32), "0"} {
		if got := Interpret([]byte(strings.Replace(line("selected", ""), "a3f9", id, 1)), "rex-1", false); got.Exit != 0 || got.Stdout != id+"\n" {
			t.Errorf("%q: %+v", id, got)
		}
	}
	for _, id := range []string{"", "A1", strings.Repeat("z", 33), "a b", "a/b", "a\\u001b[31m", "a\\nb", "a.b"} {
		if got := Interpret([]byte(strings.Replace(line("selected", ""), "a3f9", id, 1)), "rex-1", true); got.Exit != ExitError || got.Stdout != "" {
			t.Errorf("%q: %+v", id, got)
		}
	}
}

func TestNoneNeedsNoIdAndAReplyUpToSixtyFourKibIsAccepted(t *testing.T) {
	if got := Interpret([]byte(line("none", "")), "rex-1", false); got.Exit != ExitNone {
		t.Errorf("%+v", got)
	}
	filler := MaxReply - len(line("selected", `,"project":""`))
	if got := Interpret([]byte(line("selected", `,"project":"`+strings.Repeat("p", filler)+`"`)), "rex-1", false); got.Exit != 0 {
		t.Errorf("a reply of exactly 64 KiB: %+v", got)
	}
}
