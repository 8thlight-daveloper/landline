package acceptance

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/8thlight-daveloper/landline/testsupport/clock/sleeper"
)

const (
	reasonUnreadable  = "the signature header cannot be read"
	reasonUnknownName = "no active machine has that name"
	reasonStartPeriod = "it signed before the switchboard's start period ended"
	reasonMismatch    = "the signature does not match its key"
	reasonReplayed    = "the signature was already used"
	nameNotValid      = "(not a valid machine name)"
	nameMissing       = "(no name)"
)

var (
	refusalLinePattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z) refused a signed request from machine (\(not a valid machine name\)|\(no name\)|[a-z][a-z0-9-]{0,31}): (.+)$`)
	countLinePattern   = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z) (\d+) more refused signed requests in the last minute were not logged$`)
	clockReasonPattern = regexp.MustCompile(`^its clock is (\d+) seconds (ahead of|behind) the switchboard's$`)
)

type refusalLine struct {
	at           time.Time
	name, reason string
}

func (h *hostRig) outText() string {
	raw, _ := os.ReadFile(h.dataFile("switchboard.out"))
	return string(raw)
}

func refusalLinesIn(t *testing.T, out string) []refusalLine {
	t.Helper()
	var found []refusalLine
	for _, line := range completeLines(out) {
		if !strings.Contains(line, "refused a signed request") {
			continue
		}
		match := refusalLinePattern.FindStringSubmatch(line)
		if match == nil {
			t.Errorf("a refusal line is not in the form <RFC 3339 UTC time> refused a signed request from machine <name>: <reason>: %q", line)
			continue
		}
		at, err := time.Parse(time.RFC3339, match[1])
		if err != nil {
			t.Errorf("the time of %q is not RFC 3339: %v", line, err)
		}
		found = append(found, refusalLine{at: at, name: match[2], reason: match[3]})
	}
	return found
}

func completeLines(out string) []string {
	parts := strings.Split(out, "\n")
	return parts[:len(parts)-1]
}

func countLinesIn(out string) []int {
	var counts []int
	for _, line := range completeLines(out) {
		if match := countLinePattern.FindStringSubmatch(line); match != nil {
			n, _ := strconv.Atoi(match[2])
			counts = append(counts, n)
		}
	}
	return counts
}

func (h *hostRig) waitForOut(what string, ready func(out string) bool) string {
	h.t.Helper()
	deadline := time.Now().Add(pollDeadline)
	for {
		out := h.outText()
		if ready(out) {
			return out
		}
		if !time.Now().Before(deadline) {
			h.t.Fatalf("%s did not appear in switchboard.out:\n%s", what, h.clean(out))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (h *hostRig) waitForRefusalLines(want int) []refusalLine {
	h.t.Helper()
	var lines []refusalLine
	h.waitForOut(fmt.Sprintf("%d refusal lines", want), func(out string) bool {
		lines = refusalLinesIn(h.t, out)
		return len(lines) >= want
	})
	return lines
}

func strayKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func (h *hostRig) refuseUnknown(key ed25519.PrivateKey, name string, unix int64) (int, string) {
	h.t.Helper()
	return h.rawRequest("GET", "/v1/build", nil, map[string]string{"Authorization": machineAuth(key, name, unix, "GET", "/v1/build", nil)})
}

func mustBeRefused(t *testing.T, label string, status int, body string) {
	t.Helper()
	if status != http.StatusUnauthorized {
		t.Errorf("%s answered %d %s, want 401", label, status, body)
	}
}

func checkLineTime(t *testing.T, line refusalLine, before, after time.Time) {
	t.Helper()
	if line.at.Before(before.UTC().Truncate(time.Second)) || line.at.After(after.UTC()) {
		t.Errorf("the line says %s, want a time from %s to %s of the switchboard's clock", line.at.Format(time.RFC3339), before.UTC().Format(time.RFC3339), after.UTC().Format(time.RFC3339))
	}
}

func waitForSecondOfTheMinute(from, until int) {
	now := time.Now().UTC()
	if second := now.Second(); second >= from && second < until {
		return
	}
	target := now.Truncate(time.Minute).Add(time.Duration(from) * time.Second)
	if !target.After(now) {
		target = target.Add(time.Minute)
	}
	sleeper.Until(target)
}

func TestEachKindOfRefusedSignedRequestWritesOneLineWithTheRealReasonWhileTheCallerSeesTheSameAnswerForAllButTheClock(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	active := h.machine("linux-box")
	revoked := h.machine("revoked-box")
	if out, err := h.run("server", "revoke", "revoked-box"); err != nil {
		t.Fatalf("revoke: %v %s", err, h.clean(out))
	}
	h.invite("pending-box")
	before := time.Now()
	marker := "?marker=zqxv"
	registerWithMarker := registerBody("zqxv-agent")
	var replayHeader, mismatchHeader string
	signedBy := func(key ed25519.PrivateKey, name string, offset int64, method, path string, body []byte) string {
		return machineAuth(key, name, time.Now().Unix()+offset, method, path, body)
	}
	getBuild := func(header string) func() (int, string) {
		return func() (int, string) {
			return h.rawRequest("GET", "/v1/build", nil, map[string]string{"Authorization": header})
		}
	}
	cases := []struct {
		label  string
		send   func() (int, string)
		name   string
		reason func(string) bool
		clock  bool
	}{
		{"an unreadable header", getBuild("Landline-Machine garbage"), nameMissing, func(r string) bool { return r == reasonUnreadable }, false},
		{"a clock ahead", func() (int, string) {
			return getBuild(signedBy(active.key(), "linux-box", 40, "GET", "/v1/build", nil))()
		}, "linux-box", func(r string) bool { return clockLineSays(r, "ahead") }, true},
		{"a clock behind", func() (int, string) {
			return getBuild(signedBy(active.key(), "linux-box", -40, "GET", "/v1/build", nil))()
		}, "linux-box", func(r string) bool { return clockLineSays(r, "behind") }, true},
		{"an unknown name", func() (int, string) { return getBuild(signedBy(strayKey(t), "ghost", 0, "GET", "/v1/build", nil))() }, "ghost", func(r string) bool { return r == reasonUnknownName }, false},
		{"a pending name", func() (int, string) {
			return getBuild(signedBy(strayKey(t), "pending-box", 0, "GET", "/v1/build", nil))()
		}, "pending-box", func(r string) bool { return r == reasonUnknownName }, false},
		{"a revoked name", func() (int, string) {
			return getBuild(signedBy(revoked.key(), "revoked-box", 0, "GET", "/v1/build", nil))()
		}, "revoked-box", func(r string) bool { return r == reasonUnknownName }, false},
		{"a signature that does not match", func() (int, string) {
			mismatchHeader = signedBy(strayKey(t), "linux-box", 0, "POST", "/v1/register", registerWithMarker)
			return h.rawRequest("POST", "/v1/register", registerWithMarker, map[string]string{"Authorization": mismatchHeader})
		}, "linux-box", func(r string) bool { return r == reasonMismatch }, false},
		{"a replay", func() (int, string) {
			replayHeader = signedBy(active.key(), "linux-box", 0, "GET", "/v1/build"+marker, nil)
			headers := map[string]string{"Authorization": replayHeader}
			if status, _ := h.rawRequest("GET", "/v1/build"+marker, nil, headers); status != http.StatusOK {
				t.Fatalf("the first copy of a good signed request answered %d", status)
			}
			return h.rawRequest("GET", "/v1/build"+marker, nil, headers)
		}, "linux-box", func(r string) bool { return r == reasonReplayed }, false},
	}
	var refusedAnswers []string
	for i, each := range cases {
		status, body := each.send()
		mustBeRefused(t, each.label, status, body)
		if !each.clock {
			refusedAnswers = append(refusedAnswers, body)
		}
		lines := h.waitForRefusalLines(i + 1)
		line := lines[i]
		if line.name != each.name || !each.reason(line.reason) {
			t.Errorf("%s wrote name %q and reason %q, want name %q", each.label, line.name, line.reason, each.name)
		}
		checkLineTime(t, line, before, time.Now())
	}
	if got := len(refusalLinesIn(t, h.outText())); got != len(cases) {
		t.Errorf("%d refusal lines for %d refusals and one accepted request", got, len(cases))
	}
	for _, body := range refusedAnswers[1:] {
		if body != refusedAnswers[0] {
			t.Errorf("the answers differ by the reason: %q and %q", refusedAnswers[0], body)
		}
	}
	for _, real := range []string{reasonUnknownName, reasonMismatch, reasonReplayed, reasonStartPeriod, reasonUnreadable} {
		if strings.Contains(refusedAnswers[0], real) {
			t.Errorf("the answer to the caller holds the real reason %q: %s", real, refusedAnswers[0])
		}
	}
	out := h.outText()
	for label, secret := range map[string]string{
		"the shared secret": h.secret, "the public key": base64.StdEncoding.EncodeToString(active.publicKey()),
		"a path": "/v1/", "a query": "zqxv", "a nonce": nonceOf(replayHeader), "a signature": signatureOf(replayHeader),
		"a mismatching signature": signatureOf(mismatchHeader),
	} {
		if secret != "" && strings.Contains(out, secret) {
			t.Errorf("switchboard.out holds %s", label)
		}
	}
	for _, code := range h.issued {
		if strings.Contains(out, code) || strings.Contains(out, strings.ReplaceAll(code, "-", "")) {
			t.Errorf("switchboard.out holds an invite code")
		}
	}
}

func clockLineSays(reason, direction string) bool { return clockLineSaysAbout(reason, direction, 40) }

func clockLineSaysAbout(reason, direction string, seconds int) bool {
	match := clockReasonPattern.FindStringSubmatch(reason)
	if match == nil || strings.TrimSuffix(match[2], " of") != direction {
		return false
	}
	n, _ := strconv.Atoi(match[1])
	return n >= seconds-1 && n <= seconds+1
}

func signatureOf(header string) string {
	found := regexp.MustCompile(`signature=([^,\s]+)`).FindStringSubmatch(header)
	if found == nil {
		return ""
	}
	return found[1]
}

func TestARefusalInTheStartPeriodWritesTheStartPeriodReasonAndNotTheNameOrSignatureOne(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	now := h.machine("linux-box")
	early := h.machine("early-box")
	began := time.Now()
	h.restartWithoutWaiting()
	for _, each := range []struct {
		m    *machineRig
		unix int64
	}{{now, time.Now().Unix()}, {early, time.Now().Add(-4 * time.Second).Unix()}} {
		status, body := h.signed(each.m, each.unix, "GET", "/v1/build", nil)
		mustBeRefused(t, "a request signed in the start period by "+each.m.name, status, body)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Skipf("SKIPPED, NOT PASSED: the restart and two requests took %s, so the signature 4 seconds early may have become a clock refusal. This is test timing, not a product result. Rerun.", took)
	}
	lines := h.waitForRefusalLines(2)
	for i, name := range []string{"linux-box", "early-box"} {
		if lines[i].name != name || lines[i].reason != reasonStartPeriod {
			t.Errorf("line %d is %q: %q, want %q: %q", i+1, lines[i].name, lines[i].reason, name, reasonStartPeriod)
		}
	}
}

var hostileNameGroups = [][4]string{
	{"NOT-A-NAME", strings.Repeat("a", 33), "alpha\u2028line", "a:b"},
	{"1box", "-box", "box_a", "box.a"},
}

func TestANameOutsideTheMachineNameRuleIsNeverWrittenWhateverTheReason(t *testing.T) {
	t.Parallel()
	for i, group := range hostileNameGroups {
		t.Run(fmt.Sprintf("group %d", i+1), func(t *testing.T) {
			t.Parallel()
			h := startHost(t)
			key := strayKey(t)
			reasons := []func(string) bool{
				func(r string) bool { return r == reasonUnknownName },
				func(r string) bool { return clockLineSays(r, "ahead") },
				func(r string) bool { return clockLineSays(r, "behind") },
				func(r string) bool { return r == reasonUnreadable },
			}
			for j, name := range group {
				header := machineAuth(key, name, time.Now().Unix()+[]int64{0, 40, -40, 0}[j], "GET", "/v1/build", nil)
				if j == 3 {
					header = machineHeader(name, time.Now().Unix(), "x", "AAAA")
				}
				status, body := h.rawRequest("GET", "/v1/build", nil, map[string]string{"Authorization": header})
				mustBeRefused(t, "a request from "+name, status, body)
				lines := h.waitForRefusalLines(j + 1)
				if lines[j].name != nameNotValid || !reasons[j](lines[j].reason) {
					t.Errorf("a name outside the rule, %q, wrote name %q and reason %q, want %q", name, lines[j].name, lines[j].reason, nameNotValid)
				}
			}
			out := h.outText()
			for _, name := range group {
				if strings.Contains(out, name) {
					t.Errorf("switchboard.out holds the name %q that is outside the rule", name)
				}
			}
			for _, r := range out {
				if r != '\n' && (unicode.IsControl(r) || r == '\u2028' || r == '\u2029') {
					t.Errorf("switchboard.out holds the control or separator character %U", r)
				}
			}
		})
	}
}

func TestAMissingNameIsSaidSoAndNamesInsideTheRuleAreWrittenWhole(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	key := strayKey(t)
	status, body := h.rawRequest("GET", "/v1/build", nil, map[string]string{"Authorization": "Landline-Machine time=" + strconv.FormatInt(time.Now().Unix(), 10) + ", nonce=" + freshNonce() + ", signature=AAAA"})
	mustBeRefused(t, "a request with no name", status, body)
	valids := []string{"a", "a-1", strings.Repeat("b", 32)}
	for _, valid := range valids {
		status, body := h.refuseUnknown(key, valid, time.Now().Unix())
		mustBeRefused(t, "a request from "+valid, status, body)
	}
	lines := h.waitForRefusalLines(4)
	if lines[0].name != nameMissing || lines[0].reason != reasonUnreadable {
		t.Errorf("a missing name wrote %q: %q, want %q: %q", lines[0].name, lines[0].reason, nameMissing, reasonUnreadable)
	}
	for i, valid := range valids {
		if lines[1+i].name != valid || lines[1+i].reason != reasonUnknownName {
			t.Errorf("a name inside the rule, %q, wrote name %q and reason %q", valid, lines[1+i].name, lines[1+i].reason)
		}
	}
}

func TestARefusalThatIsNotASignedRequestWritesNoLineAndASignedRefusalAfterItWritesExactlyOne(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	m := h.machine("linux-box")
	m.registerAgent("alpha")
	before := len(h.outText())
	for _, each := range []struct{ label, path, header string }{
		{"a wrong shared secret", "/v1/agents", "Bearer wrong-secret-0123456789"},
		{"an unknown agent token", "/v1/agents", "Bearer not-an-agent-token"},
		{"an unknown observer token", "/v1/log", "Bearer not-an-observer-token"},
		{"no credential", "/v1/agents", ""},
	} {
		headers := map[string]string{}
		if each.header != "" {
			headers["Authorization"] = each.header
		}
		if status, body := h.rawRequest("GET", each.path, nil, headers); !refused(status) {
			t.Errorf("%s answered %d %s", each.label, status, body)
		}
	}
	if status, body := h.signed(m, time.Now().Unix(), "GET", "/v1/build", nil); status != http.StatusOK {
		t.Fatalf("a good signed request answered %d %s", status, body)
	}
	for _, each := range []struct {
		method, path string
		body         []byte
	}{{"GET", "/v1/agents", nil}, {"POST", "/v1/send", []byte(`{"to":"alpha","body":"x"}`)}} {
		if status := h.signedStatus(m, time.Now().Unix(), each.method, each.path, each.body); !refused(status) {
			t.Errorf("a machine signature on the secret-only route %s %s answered %d", each.method, each.path, status)
		}
	}
	oversize := []byte(`{"id":"alpha","harness":"claude-code","host":"mac","pad":"` + strings.Repeat("x", 1<<20) + `"}`)
	if status := h.signedStatus(m, time.Now().Unix(), "POST", "/v1/register", oversize); status == http.StatusOK {
		t.Errorf("a signed register with a body past the limit was accepted")
	}
	status, body := h.refuseUnknown(strayKey(t), "ghost", time.Now().Unix())
	mustBeRefused(t, "the proof refusal", status, body)
	lines := h.waitForRefusalLines(1)
	if len(lines) != 1 || lines[0].name != "ghost" {
		t.Errorf("lines after bearer refusals, a good request and one signed refusal: %v, want only the one for ghost", lines)
	}
	if strings.Contains(h.outText()[before:], "more refused") {
		t.Errorf("a count line appeared with nothing counted")
	}
}

func TestARunInATerminalWritesTheRefusalLineToItsStandardError(t *testing.T) {
	t.Parallel()
	w := start(t)
	header := machineAuth(strayKey(t), "ghost", time.Now().Unix(), "GET", "/v1/build", nil)
	if status, body := w.request("GET", "/v1/build", "", nil, map[string]string{"Authorization": header}); status != http.StatusUnauthorized {
		t.Fatalf("answered %d %s", status, body)
	}
	printed := w.hubPrinted("the refusal line", " refused a signed request from machine ghost: "+reasonUnknownName)
	if !refusalLinePattern.MatchString(lastLineWith(printed, "refused a signed request")) {
		t.Errorf("the line is not in the documented form: %q", lastLineWith(printed, "refused a signed request"))
	}
}

func lastLineWith(text, part string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], part) {
			return lines[i]
		}
	}
	return ""
}

const skippedForTheMinute = "SKIPPED, NOT PASSED: the requests straddled a wall-clock minute boundary, so the limiter was not exercised in one minute. This is test timing, not a product result. Rerun."

func (h *hostRig) burstInOneMinute(key ed25519.PrivateKey, names ...string) (answers []string) {
	h.t.Helper()
	started := time.Now().UTC()
	for _, name := range names {
		status, body := h.refuseUnknown(key, name, time.Now().Unix())
		mustBeRefused(h.t, "a refusal from "+name, status, body)
		answers = append(answers, body)
	}
	if time.Now().UTC().Truncate(time.Minute) != started.Truncate(time.Minute) {
		h.t.Skip(skippedForTheMinute)
	}
	return answers
}

func TestTheFirstTenDistinctPairsInAMinuteWriteALineEachTheRestAreCountedAndOneCountLineFollowsTheMinuteWhichThenStartsFresh(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	waitForSecondOfTheMinute(50, 55)
	key := strayKey(t)
	var names []string
	for n := 1; n <= 10; n++ {
		names = append(names, fmt.Sprintf("box%02d", n))
	}
	names = append(names, "box01", "box11", "box12", "box11")
	boundary := time.Now().UTC().Truncate(time.Minute).Add(time.Minute)
	answers := h.burstInOneMinute(key, names...)
	for _, body := range answers {
		if body != answers[0] {
			t.Errorf("the answers differ, logged or counted: %q and %q", answers[0], body)
		}
	}
	h.waitForRefusalLines(10)
	out := h.waitForOut("the count line", func(out string) bool { return len(countLinesIn(out)) > 0 })
	if counts := countLinesIn(out); len(counts) != 1 || counts[0] != 4 {
		t.Errorf("count lines %v, want one that says 4", counts)
	}
	lines := refusalLinesIn(t, out)
	if len(lines) != 10 {
		t.Errorf("%d refusal lines for 14 refusals, want 10", len(lines))
	}
	for _, line := range completeLines(out) {
		if match := countLinePattern.FindStringSubmatch(line); match != nil {
			at, _ := time.Parse(time.RFC3339, match[1])
			if at.Before(boundary) || at.After(boundary.Add(3*time.Second)) {
				t.Errorf("the count line says %s, want the end of the minute, %s", match[1], boundary.Format(time.RFC3339))
			}
		}
	}
	status, body := h.refuseUnknown(key, "box01", time.Now().Unix())
	mustBeRefused(t, "a refusal in the next minute", status, body)
	after := h.waitForRefusalLines(11)
	if after[10].name != "box01" {
		t.Errorf("the first refusal of the next minute from box01 wrote %q, want a line again because the pair is forgotten", after[10].name)
	}
}

func TestAMinuteWithNothingCountedWritesNoCountLine(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	waitForSecondOfTheMinute(50, 55)
	key := strayKey(t)
	h.burstInOneMinute(key, "box01", "box02", "box03")
	h.waitForRefusalLines(3)
	sleeper.Until(time.Now().UTC().Truncate(time.Minute).Add(time.Minute + 2*time.Second))
	status, body := h.refuseUnknown(key, "box04", time.Now().Unix())
	mustBeRefused(t, "a refusal in the next minute", status, body)
	out := h.waitForOut("the proof line", func(out string) bool { return len(refusalLinesIn(t, out)) >= 4 })
	if counts := countLinesIn(out); len(counts) != 0 {
		t.Errorf("a minute with a count of zero wrote count lines %v", counts)
	}
}

func rawNameHeader(nameField string, offset int64) string {
	signature := make([]byte, ed25519.SignatureSize)
	rand.Read(signature)
	return fmt.Sprintf("Landline-Machine %stime=%d, nonce=%s, signature=%s", nameField, time.Now().Unix()+offset, freshNonce(), base64.StdEncoding.EncodeToString(signature))
}

func TestTheNameOnALineIsTheTokenTheHeaderParserReadsAndAReadableNameIsWrittenWhateverElseCannotBeRead(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	unknown := func(r string) bool { return r == reasonUnknownName }
	unreadable := func(r string) bool { return r == reasonUnreadable }
	cases := []struct {
		label  string
		header func() string
		name   string
		reason func(string) bool
	}{
		{"a quoted name with a space", func() string { return rawNameHeader(`name="alpha forged", `, 0) }, nameNotValid, unknown},
		{"a percent escape", func() string { return rawNameHeader(`name=alpha%20forged, `, 40) }, nameNotValid, func(r string) bool { return clockLineSays(r, "ahead") }},
		{"a space ends the token", func() string { return rawNameHeader(`name=alpha forged, `, 0) }, "alpha", unknown},
		{"the last repeated name wins", func() string { return rawNameHeader(`name=alpha, name=bravo, `, 0) }, "bravo", unknown},
		{"a bad nonce", func() string { return "Landline-Machine name=nonce-box, time=1, nonce=x, signature=AAAA" }, "nonce-box", unreadable},
		{"a bad time", func() string {
			return "Landline-Machine name=time-box, time=abc, nonce=" + freshNonce() + ", signature=AAAA"
		}, "time-box", unreadable},
		{"a bad signature", func() string {
			return "Landline-Machine name=signature-box, time=1, nonce=" + freshNonce() + ", signature=!!!"
		}, "signature-box", unreadable},
	}
	for i, each := range cases {
		status, body := h.rawRequest("GET", "/v1/build", nil, map[string]string{"Authorization": each.header()})
		mustBeRefused(t, each.label, status, body)
		line := h.waitForRefusalLines(i + 1)[i]
		if line.name != each.name || !each.reason(line.reason) {
			t.Errorf("%s wrote %q: %q, want name %q", each.label, line.name, line.reason, each.name)
		}
	}
}

func TestTwoInvalidNamesWithOneReasonAreOnePairAndTheSecondsOfAClockRefusalAreNotPartOfIt(t *testing.T) {
	t.Parallel()
	h := startHost(t)
	key := strayKey(t)
	started := time.Now().UTC()
	for _, each := range []struct {
		name   string
		offset int64
	}{{"ALPHA", 0}, {"BRAVO", 0}, {"ghost", 30}, {"ghost", 31}, {"ghost", -30}, {"zed", 0}} {
		status, body := h.refuseUnknown(key, each.name, time.Now().Unix()+each.offset)
		mustBeRefused(t, "a request from "+each.name, status, body)
	}
	if time.Now().UTC().Truncate(time.Minute) != started.Truncate(time.Minute) {
		t.Skip(skippedForTheMinute)
	}
	lines := h.waitForRefusalLines(4)
	want := []struct{ name, direction string }{{nameNotValid, ""}, {"ghost", "ahead"}, {"ghost", "behind"}, {"zed", ""}}
	for i := range want {
		line := lines[i]
		if line.name != want[i].name || (want[i].direction == "" && line.reason != reasonUnknownName) || (want[i].direction != "" && !clockLineSaysAbout(line.reason, want[i].direction, 30)) {
			t.Errorf("line %d is %q: %q, want name %q and direction %q", i+1, line.name, line.reason, want[i].name, want[i].direction)
		}
	}
	if len(lines) != 4 {
		t.Errorf("%d lines, want 4: the second invalid name and the 31 seconds ahead share a pair with an earlier line", len(lines))
	}
}
