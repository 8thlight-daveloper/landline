package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

var hostZone = time.FixedZone("host", 5*3600+1800)

func inZone(hour, minute, second, nanosecond int) time.Time {
	return time.Date(2026, 11, 10, hour, minute, second, nanosecond, time.UTC).In(hostZone)
}

const (
	unknownNameReason   = "no active machine has that name"
	mismatchReason      = "the signature does not match its key"
	replayedReason      = "the signature was already used"
	startPeriodReason   = "it signed before the switchboard's start period ended"
	unreadableReason    = "the signature header cannot be read"
	secondMinuteStart   = "2026-11-10T12:01:00Z"
	notLoggedLineFormat = "%s %d more refused signed requests in the last minute were not logged"
)

type lineSink struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *lineSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *lineSink) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := strings.TrimSuffix(s.text.String(), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

type armedTimer struct {
	after   time.Duration
	armedAt time.Time
	run     func()
}

type recordedTimers struct {
	mu      sync.Mutex
	clock   *settableClock
	pending []armedTimer
	armed   []armedTimer
}

func (r *recordedTimers) afterFunc(after time.Duration, run func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	timer := armedTimer{after: after, armedAt: r.clock.read(), run: run}
	r.pending = append(r.pending, timer)
	r.armed = append(r.armed, timer)
}

func (r *recordedTimers) fireAll() {
	r.mu.Lock()
	due := r.pending
	r.pending = nil
	r.mu.Unlock()
	for _, timer := range due {
		timer.run()
	}
}

type refusalRig struct {
	*harness
	clock  *settableClock
	sink   *lineSink
	timers *recordedTimers
	stray  ed25519.PrivateKey
}

func startRefusing(t *testing.T) *refusalRig {
	t.Helper()
	clock := &settableClock{now: inZone(12, 0, 0, 0)}
	rig := &refusalRig{clock: clock, sink: &lineSink{}, timers: &recordedTimers{clock: clock}}
	rig.harness = startWith(t, func(cfg *Config) {
		cfg.Now = clock.read
		cfg.SignatureWindow = 5 * time.Second
		cfg.Refusals = rig.sink
		cfg.AfterFunc = rig.timers.afterFunc
	})
	_, stray, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rig.stray = stray
	clock.set(inZone(12, 0, 10, 0))
	return rig
}

func (r *refusalRig) at(second int) {
	r.clock.set(inZone(12, 0, second, 0))
}

func (r *refusalRig) refuseName(name string) int {
	r.t.Helper()
	return r.refuseNameAtOffset(name, 0)
}

func (r *refusalRig) refuseNameAtOffset(name string, seconds int64) int {
	r.t.Helper()
	authorization := machineAuthorization(r.stray, name, r.clock.read().Unix()+seconds, "GET", "/v1/build", nil)
	status, _ := r.sendWithAuthorization("GET", "/v1/build", authorization, nil)
	return status
}

func (r *refusalRig) refuseNames(names ...string) {
	r.t.Helper()
	for _, name := range names {
		if status := r.refuseName(name); status != http.StatusUnauthorized {
			r.t.Fatalf("a signed request from %s by an unknown key answered %d, want 401", name, status)
		}
	}
}

func (r *refusalRig) requireLines(want int) []string {
	r.t.Helper()
	lines := r.sink.lines()
	if len(lines) < want {
		r.t.Fatalf("want at least %d lines already written when the answer was read, got %d: %q", want, len(lines), lines)
	}
	return lines
}

func (r *refusalRig) endTheMinute() {
	r.t.Helper()
	r.clock.set(inZone(12, 1, 0, 0))
	r.timers.fireAll()
}

func nameN(prefix string, n int) string { return fmt.Sprintf("%s%02d", prefix, n) }

func refusalLine(at, name, reason string) string {
	return at + " refused a signed request from machine " + name + ": " + reason
}

func TestEachKindOfRefusedSignedRequestWritesOneLineWithTheSwitchboardsTimeToTheSecondTheNameAndTheRealReason(t *testing.T) {
	rig := startRefusing(t)
	key := rig.joinMachine("linux-box")
	otherKey := rig.joinMachine("other-box")
	rig.clock.set(inZone(12, 0, 2, 0))
	startPeriod := machineAuthorization(key, "linux-box", rig.clock.read().Unix(), "GET", "/v1/build", nil)
	rig.sendWithAuthorization("GET", "/v1/build", startPeriod, nil)
	rig.clock.set(inZone(12, 0, 20, 700*int(time.Millisecond)))
	now := rig.clock.read().Unix()
	mismatch := machineAuthorization(rig.stray, "linux-box", now, "GET", "/v1/build", nil)
	rig.sendWithAuthorization("GET", "/v1/build", mismatch, nil)
	accepted := machineAuthorization(otherKey, "other-box", now, "GET", "/v1/build", nil)
	if status, _ := rig.sendWithAuthorization("GET", "/v1/build", accepted, nil); status != http.StatusOK {
		t.Fatalf("a good signed request answered %d", status)
	}
	rig.sendWithAuthorization("GET", "/v1/build", accepted, nil)
	rig.refuseName("ghost")
	rig.refuseNameAtOffset("ghost", 30)
	rig.refuseNameAtOffset("ghost", -30)
	rig.sendWithAuthorization("GET", "/v1/build", "Landline-Machine garbage", nil)
	rig.refuseName("NOT-A-NAME")
	got := rig.requireLines(8)
	wantNow := []string{
		refusalLine("2026-11-10T12:00:02Z", "linux-box", startPeriodReason),
		refusalLine("2026-11-10T12:00:20Z", "linux-box", mismatchReason),
		refusalLine("2026-11-10T12:00:20Z", "other-box", replayedReason),
		refusalLine("2026-11-10T12:00:20Z", "ghost", unknownNameReason),
		refusalLine("2026-11-10T12:00:20Z", "ghost", "its clock is 30 seconds ahead of the switchboard's"),
		refusalLine("2026-11-10T12:00:20Z", "ghost", "its clock is 30 seconds behind the switchboard's"),
		refusalLine("2026-11-10T12:00:20Z", "(no name)", unreadableReason),
		refusalLine("2026-11-10T12:00:20Z", "(not a valid machine name)", unknownNameReason),
	}
	for i := range wantNow {
		if i >= len(got) || got[i] != wantNow[i] {
			t.Errorf("line %d: got %q, want %q", i+1, lineAt(got, i), wantNow[i])
		}
	}
	if len(got) != len(wantNow) {
		t.Errorf("%d lines, want %d, one for each refusal and none for the accepted request: %q", len(got), len(wantNow), got)
	}
}

func lineAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return "(no line)"
}

func TestTheFirstTenDistinctPairsInAMinuteWriteALineEachAndEveryOtherRefusalIsCountedInOneLineAtTheMinuteEnd(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	var names []string
	for n := 1; n <= 10; n++ {
		names = append(names, nameN("box", n))
	}
	rig.refuseNames(names...)
	lines := rig.requireLines(10)
	for i, name := range names {
		if want := refusalLine("2026-11-10T12:00:20Z", name, unknownNameReason); lines[i] != want {
			t.Errorf("line %d: %q, want %q", i+1, lines[i], want)
		}
	}
	rig.refuseNames("box11", "box01", "box11")
	rig.endTheMinute()
	lines = rig.requireLines(11)
	if want := fmt.Sprintf(notLoggedLineFormat, secondMinuteStart, 3); lines[10] != want {
		t.Errorf("the count line is %q, want %q", lines[10], want)
	}
	if len(lines) != 11 {
		t.Errorf("%d lines, want 10 refusal lines and one count line: %q", len(lines), lines)
	}
}

func TestTheSamePairTwiceInAMinuteWritesOneLineAndADifferentReasonOrNameWritesAnother(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	rig.refuseNames("ghost", "ghost", "ghost")
	rig.refuseNameAtOffset("ghost", 30)
	rig.refuseNames("other")
	lines := rig.requireLines(3)
	want := []string{
		refusalLine("2026-11-10T12:00:20Z", "ghost", unknownNameReason),
		refusalLine("2026-11-10T12:00:20Z", "ghost", "its clock is 30 seconds ahead of the switchboard's"),
		refusalLine("2026-11-10T12:00:20Z", "other", unknownNameReason),
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d: %q, want %q", i+1, lines[i], want[i])
		}
	}
	rig.endTheMinute()
	lines = rig.requireLines(4)
	if wantCount := fmt.Sprintf(notLoggedLineFormat, secondMinuteStart, 2); lines[3] != wantCount {
		t.Errorf("the count line is %q, want %q", lines[3], wantCount)
	}
}

func TestTheCountIsTheNumberOfRefusalsAndNotTheNumberOfNamesAndNoMoreThanTenLinesAreWrittenWhateverTheNames(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	for n := 1; n <= 500; n++ {
		rig.refuseNames(nameN("box", n))
	}
	rig.endTheMinute()
	lines := rig.requireLines(11)
	if want := fmt.Sprintf(notLoggedLineFormat, secondMinuteStart, 490); lines[10] != want {
		t.Errorf("the count line is %q, want %q", lines[10], want)
	}
	if len(lines) != 11 {
		t.Errorf("%d lines for 500 refusals, want 11: the first ten and one count", len(lines))
	}
}

func TestAMinuteWithNoCountWritesNoCountLineAndTheNextMinuteStartsWithNoMemoryOfTheLast(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	rig.refuseNames("ghost", "other", "third")
	rig.requireLines(3)
	rig.endTheMinute()
	rig.refuseNames("ghost")
	lines := rig.requireLines(4)
	if want := refusalLine(secondMinuteStart, "ghost", unknownNameReason); lines[3] != want {
		t.Errorf("the first refusal of the next minute wrote %q, want %q, a line again because the pair is forgotten when a minute ends", lines[3], want)
	}
	for _, line := range lines {
		if strings.Contains(line, "more refused signed requests") {
			t.Errorf("a minute with a count of zero wrote %q", line)
		}
	}
}

func TestEveryMinuteHasItsOwnTenLinesAndItsOwnCount(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	for n := 1; n <= 12; n++ {
		rig.refuseNames(nameN("box", n))
	}
	rig.endTheMinute()
	rig.requireLines(11)
	rig.clock.set(inZone(12, 1, 20, 0))
	for n := 1; n <= 12; n++ {
		rig.refuseNames(nameN("box", n))
	}
	rig.clock.set(inZone(12, 2, 0, 0))
	rig.timers.fireAll()
	lines := rig.requireLines(22)
	for i := 11; i < 21; i++ {
		if want := refusalLine("2026-11-10T12:01:20Z", nameN("box", i-10), unknownNameReason); lines[i] != want {
			t.Errorf("line %d of the second minute: %q, want %q", i+1, lines[i], want)
		}
	}
	if want := fmt.Sprintf(notLoggedLineFormat, "2026-11-10T12:02:00Z", 2); lines[21] != want {
		t.Errorf("the second count line is %q, want %q", lines[21], want)
	}
}

func TestEveryTimerTheLimiterArmsFiresAtTheEndOfTheMinuteItWasArmedIn(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	var names []string
	for n := 1; n <= 12; n++ {
		names = append(names, nameN("box", n))
	}
	rig.refuseNames(names...)
	rig.timers.mu.Lock()
	armed := append([]armedTimer{}, rig.timers.armed...)
	rig.timers.mu.Unlock()
	if len(armed) == 0 {
		t.Fatal("two refusals were counted in the minute and no timer was armed to write the count at its end")
	}
	for _, timer := range armed {
		boundary := timer.armedAt.UTC().Truncate(time.Minute).Add(time.Minute)
		if timer.after != boundary.Sub(timer.armedAt) {
			t.Errorf("a timer armed at %s was set for %s, want %s, the time to the end of that minute", timer.armedAt.Format(time.RFC3339), timer.after, boundary.Sub(timer.armedAt))
		}
	}
}

func TestARefusalThatIsNotASignedRequestWritesNoLineAndDoesNotSpendTheLimit(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	rig.register("alpha")
	for n := 0; n < 15; n++ {
		if status, _ := rig.call("GET", "/v1/agents", "wrong-secret-0123456789", nil); status != http.StatusUnauthorized {
			t.Fatalf("a wrong bearer answered %d, want 401", status)
		}
		if status, _ := rig.call("GET", "/v1/log", "not-an-agent-token", nil); status != http.StatusUnauthorized {
			t.Fatalf("an unknown token answered %d, want 401", status)
		}
	}
	var names []string
	for n := 1; n <= 10; n++ {
		names = append(names, nameN("box", n))
	}
	rig.refuseNames(names...)
	rig.requireLines(10)
	rig.endTheMinute()
	lines := rig.requireLines(10)
	if len(lines) != 10 {
		t.Errorf("%d lines, want the 10 for the signed refusals and none for the bearer refusals and no count: %q", len(lines), lines)
	}
	for _, line := range lines {
		if !strings.Contains(line, "refused a signed request from machine box") {
			t.Errorf("unexpected line %q", line)
		}
	}
}

func TestTheAnswerToTheCallerIsTheSameWhetherOrNotItsRefusalWasLogged(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	var first string
	for n := 1; n <= 14; n++ {
		authorization := machineAuthorization(rig.stray, nameN("box", n), rig.clock.read().Unix(), "GET", "/v1/build", nil)
		status, raw := rig.sendWithAuthorization("GET", "/v1/build", authorization, nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("refusal %d answered %d", n, status)
		}
		if first == "" {
			first = string(raw)
		}
		if string(raw) != first {
			t.Errorf("refusal %d answered %q, refusal 1 answered %q", n, raw, first)
		}
	}
}

func randomSignature() string {
	raw := make([]byte, ed25519.SignatureSize)
	rand.Read(raw)
	return base64.StdEncoding.EncodeToString(raw)
}

func (r *refusalRig) sendRawNameField(nameField string, seconds int64) int {
	r.t.Helper()
	unix := r.clock.read().Unix() + seconds
	header := fmt.Sprintf("Landline-Machine %stime=%d, nonce=%s, signature=%s", nameField, unix, randomNonce(), randomSignature())
	status, _ := r.sendWithAuthorization("GET", "/v1/build", header, nil)
	return status
}

func TestTheNameOnALineIsTheTokenTheHeaderParserReadsAndNothingIsDecoded(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	rig.sendRawNameField(`name="alpha forged", `, 0)
	rig.sendRawNameField(`name=alpha%20forged, `, 40)
	rig.sendRawNameField(`name=alpha forged, `, 0)
	rig.sendRawNameField(`name=alpha, name=bravo, `, 0)
	rig.sendRawNameField(`name=nonce-box, `, 0)
	want := []string{
		refusalLine("2026-11-10T12:00:20Z", "(not a valid machine name)", unknownNameReason),
		refusalLine("2026-11-10T12:00:20Z", "(not a valid machine name)", "its clock is 40 seconds ahead of the switchboard's"),
		refusalLine("2026-11-10T12:00:20Z", "alpha", unknownNameReason),
		refusalLine("2026-11-10T12:00:20Z", "bravo", unknownNameReason),
		refusalLine("2026-11-10T12:00:20Z", "nonce-box", unknownNameReason),
	}
	got := rig.requireLines(len(want))
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %q, want %q", i+1, got[i], want[i])
		}
	}
}

func TestAReadableNameThatPassesTheRuleIsWrittenEvenWhenTheNonceTheTimeOrTheSignatureCannotBeRead(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	for _, header := range []string{
		"Landline-Machine name=nonce-box, time=1, nonce=x, signature=AAAA",
		"Landline-Machine name=time-box, time=abc, nonce=" + randomNonce() + ", signature=AAAA",
		"Landline-Machine name=signature-box, time=1, nonce=" + randomNonce() + ", signature=!!!",
		"Landline-Machine time=1, nonce=x, signature=AAAA",
	} {
		rig.sendWithAuthorization("GET", "/v1/build", header, nil)
	}
	got := rig.requireLines(4)
	for i, name := range []string{"nonce-box", "time-box", "signature-box", "(no name)"} {
		if want := refusalLine("2026-11-10T12:00:20Z", name, unreadableReason); got[i] != want {
			t.Errorf("line %d: %q, want %q", i+1, got[i], want)
		}
	}
}

func TestThePairIsTheShownNameAndTheReasonWithItsDirectionAndNotTheSecondsOrTheRawName(t *testing.T) {
	rig := startRefusing(t)
	rig.at(20)
	rig.refuseNames("ALPHA", "BRAVO")
	rig.refuseNameAtOffset("ghost", 30)
	rig.refuseNameAtOffset("ghost", 31)
	rig.refuseNameAtOffset("ghost", -30)
	got := rig.requireLines(3)
	want := []string{
		refusalLine("2026-11-10T12:00:20Z", "(not a valid machine name)", unknownNameReason),
		refusalLine("2026-11-10T12:00:20Z", "ghost", "its clock is 30 seconds ahead of the switchboard's"),
		refusalLine("2026-11-10T12:00:20Z", "ghost", "its clock is 30 seconds behind the switchboard's"),
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %q, want %q", i+1, got[i], want[i])
		}
	}
	rig.endTheMinute()
	got = rig.requireLines(4)
	if wantCount := fmt.Sprintf(notLoggedLineFormat, secondMinuteStart, 2); len(got) != 4 || got[3] != wantCount {
		t.Errorf("lines %q, want three lines and then %q, for the second invalid name and the 31 seconds ahead", got, wantCount)
	}
}

func TestAnOutcomeOutsideTheSixReasonsWritesNoLineAMachineSignatureOnASecretOnlyRouteAndAnUnreadableBody(t *testing.T) {
	rig := startRefusing(t)
	key := rig.joinMachine("linux-box")
	rig.at(20)
	now := rig.clock.read().Unix()
	if status, _ := rig.sendWithAuthorization("GET", "/v1/agents", machineAuthorization(key, "linux-box", now, "GET", "/v1/agents", nil), nil); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Fatalf("a machine signature on a secret-only route answered %d", status)
	}
	oversize := []byte(`{"id":"alpha","harness":"claude-code","host":"mac","pad":"` + strings.Repeat("x", 1<<20) + `"}`)
	if status, _ := rig.sendWithAuthorization("POST", "/v1/register", machineAuthorization(key, "linux-box", now, "POST", "/v1/register", oversize), oversize); status == http.StatusOK {
		t.Fatal("a body past the limit was accepted")
	}
	if lines := rig.sink.lines(); len(lines) != 0 {
		t.Errorf("lines for refusals outside the six reasons: %q", lines)
	}
	rig.endTheMinute()
	if lines := rig.sink.lines(); len(lines) != 0 {
		t.Errorf("lines or a count after the minute: %q", lines)
	}
}
