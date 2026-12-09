package acceptance

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

const selectionInstance = "rex-1"

var replyFields = map[string]bool{
	"status": true, "instance": true, "filter": true, "server": true, "snapshot_at": true,
	"identity": true, "id": true, "host": true, "harness": true, "project": true, "state": true,
}

func (r selectionResult) expectOneLineReason(t *testing.T) {
	t.Helper()
	if r.code == 0 || !oneLine(r.stderr) {
		t.Fatalf("a non-zero answer needs a one line reason: %+v", r.binResult)
	}
}

func expectOnlyReplyFields(t *testing.T, reply map[string]any) {
	t.Helper()
	var extra []string
	for key := range reply {
		if !replyFields[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Errorf("the reply holds fields the reference does not list: %v", extra)
	}
}

func (n *navigatorWorld) expectBare(instance string, code int, stdout string) {
	n.t.Helper()
	result := n.query(instance)
	if result.code != code || result.stdout != stdout {
		n.t.Fatalf("want exit %d stdout %q, got %+v", code, stdout, result)
	}
	if code != 0 && !oneLine(result.stderr) {
		n.t.Fatalf("exit %d needs a one line reason, got %q", code, result.stderr)
	}
}

func (n *navigatorWorld) selectedRig(project string, ids ...string) *navigator {
	n.t.Helper()
	n.registerClaims(project, ids...)
	return n.startNavigator(selectionInstance, ids...)
}

func TestNothingIsSelectedBeforeAMoveKeyAndTheQueryAnswersNoneInBothModes(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1", "b1")
	nav.waitScreen("b1")
	n.expectBare(selectionInstance, 3, "")
	answer := n.queryJSON(selectionInstance)
	answer.expectOneLineReason(t)
	if answer.code != 3 || answer.reply["status"] != "none" || answer.reply["instance"] != selectionInstance {
		t.Fatalf("%+v", answer)
	}
	if _, present := answer.reply["id"]; present {
		t.Error("a none reply names an agent")
	}
	if _, present := answer.reply["identity"]; present {
		t.Error("a none reply carries an identity marker")
	}
	for _, key := range []string{"filter", "server", "snapshot_at"} {
		if _, present := answer.reply[key]; !present {
			t.Errorf("the none reply has no %s", key)
		}
	}
	expectOnlyReplyFields(t, answer.reply)
	nav.press("p")
	n.waitFilter(selectionInstance, "team")
	n.expectBare(selectionInstance, 3, "")
	if nav.anyRowReverse("a1", "b1") {
		t.Error("a row shows in reverse video before any move key")
	}
}

func TestNoneStaysNoneWhenTheSnapshotGrowsStale(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.selectedRig("team", "a1")
	n.stop()
	time.Sleep(3 * time.Second)
	n.expectBare(selectionInstance, 3, "")
	if reply := n.queryJSON(selectionInstance).reply; reply["status"] != "none" {
		t.Errorf("%v", reply)
	}
}

func TestBeforeAnySnapshotTheStatusIsNoneWithNoSnapshotTimeAndAMoveKeyIsIgnored(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	env := withoutNoColor(withEnv(n.env, "LANDLINE_URL=http://"+freeAddr(t)))
	nav := n.startNavigatorWith(env, "navigate", "--instance", selectionInstance, "--interval", navigatorInterval)
	nav.instance = selectionInstance
	nav.waitListening()
	nav.press("j", keyDown)
	time.Sleep(1500 * time.Millisecond)
	n.expectBare(selectionInstance, 3, "")
	reply := n.queryJSON(selectionInstance).reply
	if reply["status"] != "none" {
		t.Errorf("%v", reply)
	}
	if _, present := reply["snapshot_at"]; present {
		t.Errorf("a navigator that never had a snapshot reports a snapshot time: %v", reply)
	}
}

func TestASelectionDoesNotSurviveARestartOfTheNavigator(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1", "b1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	nav.press("q")
	nav.waitExit(10 * time.Second)
	n.startNavigator(selectionInstance, "a1")
	n.expectBare(selectionInstance, 3, "")
	n.expectSelection(selectionInstance, "none", "", 3)
}

func TestAnAgentWhoseProcessStopsWhileStillListedStaysSelectedAsDisconnected(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t, "--grace", "10s")
	process := n.startMCP(t.TempDir(), "--project", "team")
	process.handshake("claude-code", "1.0.0")
	id := idInRegisterResult(t, process.tool("landline_register", `{"model":"opus"}`))
	n.waitState(id, "connected")
	nav := n.startNavigator(selectionInstance, id)
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", id)
	process.stop()
	n.waitState(id, "disconnected")
	answer := n.waitSelection(selectionInstance, "the disconnected state", func(r selectionResult) bool { return r.reply["state"] == "disconnected" })
	time.Sleep(1500 * time.Millisecond)
	later := n.expectSelection(selectionInstance, "selected", id, 0)
	if later.reply["state"] != "disconnected" || answer.code != 0 {
		t.Errorf("%+v then %+v", answer, later)
	}
}

func TestAnAttachWithATaskAModelOrAnEffortLeavesTheSelectionSelected(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	tokens := n.registerClaims("team", "a1", "b1")
	n.keepAliveEach(tokens)
	nav := n.startNavigator(selectionInstance, "a1", "b1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	if status, text := n.post("/v1/attach", tokens["a1"], map[string]string{"model": "opus", "effort": "high"}); status != http.StatusOK {
		t.Fatalf("%d %s", status, text)
	}
	if status, text := n.post("/v1/status", tokens["a1"], map[string]string{"task": "ship the parser fix"}); status != http.StatusOK {
		t.Fatalf("%d %s", status, text)
	}
	time.Sleep(2 * time.Second)
	if status, text := n.request("GET", "/v1/agents", tokens["b1"], nil, nil); status != http.StatusOK || !strings.Contains(text, "ship the parser fix") || !strings.Contains(text, "opus") {
		t.Fatalf("the list does not show the new values: %d %s", status, text)
	}
	n.expectSelection(selectionInstance, "selected", "a1", 0)
}

func TestTheFirstMoveKeySelectsTheFirstRowWhicheverKeyItIs(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1", "b1", "c1")
	for name, key := range map[string]string{"j": "j", "k": "k", "down": keyDown, "up": keyUp} {
		nav := n.startNavigator("first-"+name, "a1", "c1")
		nav.press(key)
		n.waitStatus("first-"+name, "selected", "a1")
		n.expectBare("first-"+name, 0, "a1\n")
		nav.press("q")
		nav.waitExit(10 * time.Second)
	}
}

func TestAMoveKeyStopsAtTheFirstAndLastRowAndNeverWraps(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1", "b1", "c1")
	nav.press("j", "j", "j", "j", "j")
	nav.flush()
	n.expectBare(selectionInstance, 0, "c1\n")
	nav.press(keyDown)
	nav.flush()
	n.expectBare(selectionInstance, 0, "c1\n")
	nav.press("k", "k", "k", "k", "k")
	nav.flush()
	n.expectBare(selectionInstance, 0, "a1\n")
	nav.press(keyUp)
	nav.flush()
	n.expectBare(selectionInstance, 0, "a1\n")
	nav.press("j")
	nav.flush()
	n.expectBare(selectionInstance, 0, "b1\n")
}

func TestTheSelectedRowAloneShowsInReverseVideoAndOnlyAfterAMoveKey(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1", "b1")
	if nav.anyRowReverse("a1", "b1") {
		t.Fatal("a row shows in reverse video before any move")
	}
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	nav.waitRowReverse(true, "a1")
	nav.waitRowReverse(false, "b1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "b1")
	nav.waitRowReverse(true, "b1")
	nav.waitRowReverse(false, "a1")
}

func TestAFreshSelectionPrintsTheBareIdAndTheJSONHoldsTheListedFieldsAndNoSessionOrToken(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	claim := claimOf("a1", "team")
	claim.folder, claim.branch, claim.worktree = "/work/a", "main", "main"
	token := n.registerClaim(claim)
	nav := n.startNavigator(selectionInstance, "a1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	n.expectBare(selectionInstance, 0, "a1\n")
	if result := n.query(selectionInstance); result.stderr != "" {
		t.Errorf("a fresh selection wrote %q on standard error", result.stderr)
	}
	answer := n.queryJSON(selectionInstance)
	if answer.code != 0 || strings.Count(answer.stdout, "\n") != 1 {
		t.Fatalf("%+v", answer)
	}
	want := map[string]any{
		"status": "selected", "instance": selectionInstance, "filter": nil, "id": "a1", "host": "devbox",
		"harness": "claude-code", "project": "team", "identity": "unverified", "state": "disconnected",
	}
	for key, value := range want {
		if got, present := answer.reply[key]; !present || got != value {
			t.Errorf("%s is %v, want %v", key, got, value)
		}
	}
	if !strings.Contains(answer.reply["server"].(string), n.addr[strings.LastIndex(n.addr, ":")+1:]) {
		t.Errorf("server is %v, the address is %s", answer.reply["server"], n.addr)
	}
	if stamp, _ := answer.reply["snapshot_at"].(string); !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(stamp) {
		t.Errorf("snapshot_at is %q", stamp)
	}
	expectOnlyReplyFields(t, answer.reply)
	for _, secretText := range []string{secret, token} {
		if secretText != "" && strings.Contains(answer.stdout, secretText) {
			t.Error("the reply holds a secret or a token")
		}
	}
}

func TestAConnectedAgentIsSelectedWithStateConnected(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	id := n.selfRegisteredWithProject("live", "team")
	nav := n.startNavigator(selectionInstance, id)
	nav.press("j")
	answer := n.waitStatus(selectionInstance, "selected", id)
	if answer.reply["state"] != "connected" || answer.code != 0 {
		t.Errorf("%+v", answer)
	}
}

func TestPCyclesTheFilterThroughAllAndEachProjectInOrderAndNeverMovesTheSelection(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaim(claimOf("a1", "x"))
	n.registerClaim(claimOf("b1", "y"))
	n.registerClaim(claimOf("c1", ""))
	nav := n.startNavigator(selectionInstance, "a1", "b1", "c1")
	for _, want := range []any{"x", "y", nil, "x"} {
		nav.press("p")
		n.waitFilter(selectionInstance, want)
		n.expectBare(selectionInstance, 3, "")
	}
	nav.press("p", "p")
	n.waitFilter(selectionInstance, nil)
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	for _, want := range []any{"x", "y", nil} {
		nav.press("p")
		n.waitFilter(selectionInstance, want)
		answer := n.queryJSON(selectionInstance)
		if answer.reply["id"] != "a1" || answer.reply["status"] != "selected" || answer.code != 0 || answer.reply["project"] != "x" {
			t.Errorf("filter %v: %+v", want, answer)
		}
	}
}

func TestTheProjectFlagSetsTheFirstFilterAndPFromAProjectWithNoRowGoesToAll(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	first := n.launchNavigator("with-project", "--project", "team")
	first.waitListening()
	if reply := n.queryJSON("with-project").reply; reply["filter"] != "team" {
		t.Errorf("the first filter is %v", reply["filter"])
	}
	second := n.launchNavigator("no-rows", "--project", "nothing-here")
	second.waitListening()
	if reply := n.queryJSON("no-rows").reply; reply["filter"] != "nothing-here" {
		t.Errorf("the first filter is %v", reply["filter"])
	}
	second.press("p")
	n.waitFilter("no-rows", nil)
}

func TestAFilterThatHidesTheSelectedAgentLeavesItSelectedWithTheFilterAndTheNextMoveKeyPicksAVisibleRow(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		key  string
		want string
	}{"j picks the first visible row": {"j", "b1"}, "k picks the last visible row": {"k", "d1"}} {
		n := startNavigatorWorld(t)
		n.registerClaim(claimOf("a1", "x"))
		n.registerClaims("y", "b1", "c1", "d1")
		instance := "hidden-" + test.key
		nav := n.startNavigator(instance, "a1", "d1")
		nav.press("j")
		n.waitStatus(instance, "selected", "a1")
		nav.press("p", "p")
		n.waitFilter(instance, "y")
		hidden := n.queryJSON(instance)
		if hidden.code != 0 || hidden.reply["status"] != "selected" || hidden.reply["id"] != "a1" || hidden.reply["project"] != "x" {
			t.Fatalf("%s: a hidden selection: %+v", name, hidden)
		}
		nav.press(test.key)
		n.waitStatus(instance, "selected", test.want)
		if answer := n.queryJSON(instance); answer.reply["filter"] != "y" {
			t.Errorf("%s: %+v", name, answer.reply)
		}
	}
}

func TestAnAgentWithNoProjectIsNeverVisibleUnderAProjectFilter(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("y", "b1", "c1")
	n.registerClaim(claimOf("z0", ""))
	nav := n.launchNavigator(selectionInstance, "--project", "y")
	nav.waitListening()
	nav.waitScreen("c1")
	nav.press("j", "j", "j", "j", "j")
	nav.press("p")
	n.waitFilter(selectionInstance, nil)
	n.expectBare(selectionInstance, 0, "c1\n")
}

func TestAMoveKeyWithNoVisibleRowChangesNothing(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	nav := n.launchNavigator(selectionInstance, "--project", "nothing-here")
	nav.waitListening()
	n.waitSnapshot(selectionInstance)
	nav.press("j", "k", keyDown)
	nav.press("p")
	n.waitFilter(selectionInstance, nil)
	n.expectBare(selectionInstance, 3, "")
}

func TestARefreshThatReordersTheRowsKeepsTheSelectionOnTheSameAgent(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "b1", "c1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "c1")
	n.registerClaims("team", "a0", "b0")
	nav.waitScreen("b0")
	nav.press("r")
	n.expectBare(selectionInstance, 0, "c1\n")
	nav.press("k")
	nav.flush()
	n.expectBare(selectionInstance, 0, "b1\n")
}

func TestAChangeOfHostHarnessSessionFolderBranchOrWorktreeMakesTheSelectionChangedWithTheCurrentValues(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	fields := []string{"host", "harness", "session", "folder", "branch", "worktree"}
	claims := map[string]agentClaim{}
	var ids []string
	for index, field := range fields {
		id := "c" + string(rune('1'+index))
		claim := claimOf(id, "team")
		claim.folder, claim.branch, claim.worktree = "/work/"+id, "main", "wt-"+id
		n.registerClaim(claim)
		claims[field], ids = claim, append(ids, id)
	}
	nav := n.startNavigator(selectionInstance, ids...)
	for index, field := range fields {
		nav.press("j")
		n.waitStatus(selectionInstance, "selected", ids[index])
		changed := claims[field]
		switch field {
		case "host":
			changed.host = "otherbox"
		case "harness":
			changed.harness = "codex"
		case "session":
			changed.session = "s-other"
		case "folder":
			changed.folder = "/work/elsewhere"
		case "branch":
			changed.branch = "other"
		case "worktree":
			changed.worktree = "wt-other"
		}
		n.registerClaim(changed)
		answer := n.waitStatus(selectionInstance, "changed", ids[index])
		if answer.code != 4 || answer.stdout == "" {
			t.Fatalf("%s: %+v", field, answer)
		}
		bare := n.query(selectionInstance)
		if bare.code != 4 || bare.stdout != "" || !oneLine(bare.stderr) {
			t.Errorf("%s: %+v", field, bare)
		}
		if answer.reply["host"] != changed.host || answer.reply["harness"] != changed.harness || answer.reply["state"] == nil || answer.reply["identity"] != "unverified" {
			t.Errorf("%s: the reply does not carry the current values: %v", field, answer.reply)
		}
		expectOnlyReplyFields(t, answer.reply)
	}
}

func TestANewProjectOnTheSameRegistrationIsNotAChangeAndTheReplyCarriesTheCurrentProject(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	tokens := n.registerClaims("team", "a1")
	nav := n.startNavigator(selectionInstance, "a1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	if status, body := n.post("/v1/attach", tokens["a1"], map[string]string{"project": "moved"}); status != http.StatusOK {
		t.Fatalf("attach: %d %s", status, body)
	}
	answer := n.waitSelection(selectionInstance, "the new project", func(r selectionResult) bool { return r.reply["project"] == "moved" })
	if answer.code != 0 || answer.reply["status"] != "selected" {
		t.Errorf("%+v", answer)
	}
	time.Sleep(1200 * time.Millisecond)
	n.expectSelection(selectionInstance, "selected", "a1", 0)
}

func TestChangedStaysEvenWhenTheFieldsChangeBackUntilAMoveKeyLandsOnTheRowWithTheNewBaseline(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	original := claimOf("a1", "team")
	n.registerClaim(original)
	n.registerClaims("team", "b1")
	nav := n.startNavigator(selectionInstance, "a1", "b1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	moved := original
	moved.host = "otherbox"
	n.registerClaim(moved)
	n.waitStatus(selectionInstance, "changed", "a1")
	n.registerClaim(original)
	time.Sleep(1500 * time.Millisecond)
	n.expectSelection(selectionInstance, "changed", "a1", 4)
	nav.press("k")
	n.waitStatus(selectionInstance, "selected", "a1")
	n.registerClaim(moved)
	n.waitStatus(selectionInstance, "changed", "a1")
	if reply := n.queryJSON(selectionInstance).reply; reply["host"] != "otherbox" {
		t.Errorf("%v", reply)
	}
}

func TestAMoveKeyThatStopsOnTheSameRowClearsChangedAndTakesTheCurrentValuesAsTheBaseline(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	last := claimOf("b1", "team")
	n.registerClaim(last)
	nav := n.startNavigator(selectionInstance, "a1", "b1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "b1")
	changed := last
	changed.harness = "codex"
	n.registerClaim(changed)
	n.waitStatus(selectionInstance, "changed", "b1")
	nav.press("j")
	answer := n.waitStatus(selectionInstance, "selected", "b1")
	if answer.code != 0 || answer.reply["harness"] != "codex" {
		t.Errorf("%+v", answer)
	}
	time.Sleep(1200 * time.Millisecond)
	n.expectSelection(selectionInstance, "selected", "b1", 0)
}

func (n *navigatorWorld) graceRig(ids ...string) *navigator {
	n.t.Helper()
	n.keepAliveEach(n.registerClaims("team", ids...))
	return n.startNavigator(selectionInstance, ids...)
}

func startGraceWorld(t *testing.T) *navigatorWorld {
	t.Helper()
	return startNavigatorWorld(t, "--grace", navigatorGrace)
}

func TestAnAgentThatLeavesTheListReportsGoneWithTheLastKnownValuesAndNoState(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1", "b1", "c1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "b1")
	n.letGo("b1")
	n.waitForgotten("b1")
	answer := n.waitStatus(selectionInstance, "gone", "b1")
	if answer.code != 4 || answer.reply["host"] != "devbox" || answer.reply["harness"] != "claude-code" || answer.reply["project"] != "team" || answer.reply["identity"] != "unverified" {
		t.Errorf("%+v", answer)
	}
	if _, present := answer.reply["state"]; present {
		t.Error("a gone reply carries a state")
	}
	bare := n.query(selectionInstance)
	if bare.code != 4 || bare.stdout != "" || !oneLine(bare.stderr) {
		t.Errorf("%+v", bare)
	}
	nav.waitScreenMatch(`b1[^\n]*\bgone\b`)
	nav.waitRowReverse(true, "b1", "gone")
	nav.waitRowReverse(false, "a1")
	time.Sleep(1500 * time.Millisecond)
	n.expectSelection(selectionInstance, "gone", "b1", 4)
}

func TestTheNextMoveKeyFromAGhostRowSelectsTheNeighbourOnItsSideAndFallsBackToTheOtherSideAtAnEnd(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		selectKeys []string
		ghost      string
		key        string
		want       string
	}{
		{"j after a middle ghost", []string{"j", "j"}, "b1", "j", "c1"},
		{"k after a middle ghost", []string{"j", "j"}, "b1", "k", "a1"},
		{"j after a last row ghost", []string{"j", "j", "j"}, "c1", "j", "b1"},
		{"k after a first row ghost", []string{"j"}, "a1", "k", "b1"},
	}
	for _, c := range cases {
		n := startGraceWorld(t)
		nav := n.graceRig("a1", "b1", "c1")
		nav.press(c.selectKeys...)
		n.waitStatus(selectionInstance, "selected", c.ghost)
		n.letGo(c.ghost)
		n.waitForgotten(c.ghost)
		n.waitStatus(selectionInstance, "gone", c.ghost)
		nav.press(c.key)
		answer := n.waitStatus(selectionInstance, "selected", c.want)
		if answer.code != 0 {
			t.Errorf("%s: %+v", c.name, answer)
		}
	}
}

func TestAGhostWithNoOtherVisibleRowStaysSelectedAsGoneWhateverKeyIsPressed(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	n.letGo("a1")
	n.waitForgotten("a1")
	n.waitStatus(selectionInstance, "gone", "a1")
	nav.press("j", "k", keyDown, keyUp)
	time.Sleep(1500 * time.Millisecond)
	n.expectSelection(selectionInstance, "gone", "a1", 4)
}

func TestAGhostsProjectDoesNotAddAProjectToTheCycleOfP(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	tokens := map[string]string{"a1": n.registerClaim(claimOf("a1", "team")), "g1": n.registerClaim(claimOf("g1", "zsolo"))}
	n.keepAliveEach(tokens)
	nav := n.startNavigator(selectionInstance, "a1", "g1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "g1")
	n.letGo("g1")
	n.waitForgotten("g1")
	n.waitStatus(selectionInstance, "gone", "g1")
	for _, want := range []any{"team", nil, "team"} {
		nav.press("p")
		n.waitFilter(selectionInstance, want)
	}
}

func TestGoneStaysEvenWhenTheSameIdRegistersAgainAndAMoveKeyOntoTheLiveRowTakesItsValuesAsTheBaseline(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1", "b1", "c1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "b1")
	n.letGo("b1")
	n.waitForgotten("b1")
	n.waitStatus(selectionInstance, "gone", "b1")
	returned := claimOf("b1", "zz")
	returned.host = "otherbox"
	n.keepAlive(n.registerClaim(returned))
	n.waitSelection(selectionInstance, "the new b1 in the list", func(selectionResult) bool { return n.state("b1") != "" })
	time.Sleep(1500 * time.Millisecond)
	nav.waitRowReverse(true, "b1", "gone")
	nav.waitLiveRowNotReverse("b1", "gone")
	answer := n.expectSelection(selectionInstance, "gone", "b1", 4)
	if answer.reply["host"] != "devbox" || answer.reply["project"] != "team" {
		t.Errorf("a gone reply carries %v, not the last known values", answer.reply)
	}
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "c1")
	nav.press("j")
	landed := n.waitStatus(selectionInstance, "selected", "b1")
	if landed.reply["host"] != "otherbox" || landed.reply["project"] != "zz" || landed.code != 0 {
		t.Errorf("%+v", landed)
	}
	time.Sleep(1200 * time.Millisecond)
	n.expectSelection(selectionInstance, "selected", "b1", 0)
}

func TestGoneStaysWhenTheSameIdRegistersAgainWithTheSameClaims(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1", "b1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "b1")
	n.letGo("b1")
	n.waitForgotten("b1")
	n.waitStatus(selectionInstance, "gone", "b1")
	n.keepAlive(n.registerClaim(claimOf("b1", "team")))
	n.waitSelection(selectionInstance, "the new b1 in the list", func(selectionResult) bool { return n.state("b1") != "" })
	time.Sleep(1500 * time.Millisecond)
	n.expectSelection(selectionInstance, "gone", "b1", 4)
	nav.waitRowReverse(true, "b1", "gone")
	nav.waitLiveRowNotReverse("b1", "gone")
}

func TestAChangedSelectionWhoseAgentThenLeavesIsGone(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1", "b1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	changed := claimOf("a1", "team")
	changed.host = "otherbox"
	keepChanged := n.keepAlive(n.registerClaim(changed))
	n.waitStatus(selectionInstance, "changed", "a1")
	keepChanged()
	n.waitStatus(selectionInstance, "gone", "a1")
}

func TestAServerThatStopsMakesTheSelectionStaleWithExitFourAndTheLastKnownValues(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1", "b1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	n.stop()
	answer := n.waitStatus(selectionInstance, "stale", "a1")
	if answer.code != 4 || answer.reply["state"] != "disconnected" || answer.reply["host"] != "devbox" || answer.reply["identity"] != "unverified" {
		t.Errorf("%+v", answer)
	}
	bare := n.query(selectionInstance)
	if bare.code != 4 || bare.stdout != "" || !oneLine(bare.stderr) {
		t.Errorf("%+v", bare)
	}
	expectOnlyReplyFields(t, answer.reply)
}

func TestChangedAndGoneKeepTheirStatusOverStaleWhenTheServerStops(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"changed", "gone"} {
		n := startGraceWorld(t)
		nav := n.graceRig("a1", "b1")
		nav.press("j")
		n.waitStatus(selectionInstance, "selected", "a1")
		if status == "changed" {
			changed := claimOf("a1", "team")
			changed.host = "otherbox"
			n.keepAlive(n.registerClaim(changed))
		} else {
			n.letGo("a1")
		}
		n.waitStatus(selectionInstance, status, "a1")
		n.stop()
		time.Sleep(3 * time.Second)
		n.expectSelection(selectionInstance, status, "a1", 4)
	}
}

func TestASnapshotStillCountsAsFreshWellInsideTwoIntervalsAndGoesStaleAfterThem(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	nav := n.launchNavigatorEvery("6s", selectionInstance)
	nav.waitListening()
	nav.waitScreen("a1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	nav.press("r")
	time.Sleep(400 * time.Millisecond)
	n.stop()
	time.Sleep(8 * time.Second)
	n.expectSelection(selectionInstance, "selected", "a1", 0)
	n.waitStatus(selectionInstance, "stale", "a1")
}

func TestAMoveKeyIsIgnoredWhileTheSnapshotIsStaleSoAMoveNeverSelectsFromOldRows(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1", "b1", "c1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	n.signalHub(sigStop)
	defer n.signalHub(sigCont)
	n.waitStatus(selectionInstance, "stale", "a1")
	nav.press("j", "j")
	nav.flush()
	n.signalHub(sigCont)
	time.Sleep(1500 * time.Millisecond)
	answer := n.waitSelection(selectionInstance, "a fresh snapshot", func(r selectionResult) bool { return r.reply["status"] == "selected" })
	if answer.reply["id"] != "a1" {
		t.Errorf("a move key landed while the snapshot was stale: %+v", answer)
	}
}

func TestAMoveKeyDoesNothingForAGoneSelectionWhileTheServerIsAway(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1", "b1", "c1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "b1")
	n.letGo("b1")
	n.waitForgotten("b1")
	n.waitStatus(selectionInstance, "gone", "b1")
	n.signalHub(sigStop)
	defer n.signalHub(sigCont)
	time.Sleep(3 * time.Second)
	nav.press("j", "k")
	nav.flush()
	if answer := n.queryJSON(selectionInstance); answer.reply["id"] != "b1" || answer.reply["status"] != "gone" {
		t.Fatalf("a move key changed a gone selection while no snapshot could succeed: %+v", answer)
	}
	n.signalHub(sigCont)
	time.Sleep(2 * time.Second)
	if answer := n.queryJSON(selectionInstance); answer.reply["id"] != "b1" {
		t.Errorf("the selection moved to %v", answer.reply["id"])
	}
}

func TestAfterAServerRestartTheSelectionIsGoneAndOneKeySelectsAgain(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	nav := n.selectedRig("team", "a1")
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "a1")
	n.stop()
	restarted := startNavigatorWorldAt(t, n.home, n.addr)
	answer := restarted.waitStatus(selectionInstance, "gone", "a1")
	if answer.code != 4 {
		t.Errorf("%+v", answer)
	}
	restarted.registerClaims("team", "a1", "z9")
	nav.waitScreen("z9")
	restarted.expectSelection(selectionInstance, "gone", "a1", 4)
	nav.press("j")
	restarted.waitStatus(selectionInstance, "selected", "a1")
}

func TestPLeavesAChangedOrGoneSelectionLatchedAndOnlyAMoveKeyClearsIt(t *testing.T) {
	t.Parallel()
	n := startGraceWorld(t)
	nav := n.graceRig("a1", "b1", "c1")
	nav.press("j", "j")
	n.waitStatus(selectionInstance, "selected", "b1")
	changed := claimOf("b1", "team")
	changed.host = "otherbox"
	n.keepAlive(n.registerClaim(changed))
	n.waitStatus(selectionInstance, "changed", "b1")
	for _, want := range []any{"team", nil} {
		nav.press("p")
		n.waitFilter(selectionInstance, want)
		n.expectSelection(selectionInstance, "changed", "b1", 4)
	}
	nav.press("j")
	n.waitStatus(selectionInstance, "selected", "c1")
	n.letGo("c1")
	n.waitForgotten("c1")
	n.waitStatus(selectionInstance, "gone", "c1")
	for _, want := range []any{"team", nil} {
		nav.press("p")
		n.waitFilter(selectionInstance, want)
		n.expectSelection(selectionInstance, "gone", "c1", 4)
	}
	nav.press("k")
	n.waitStatus(selectionInstance, "selected", "b1")
}

func TestAGhostRowHiddenByTheFilterStillSortsWhereItWasSoTheNextMoveKeyFollowsItsPosition(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		ghostProject string
		presses      int
		want         string
	}{
		{"a ghost that sorts after the visible rows", "zz", 4, "e1"},
		{"a ghost that sorts before the visible rows", "aa", 1, "c1"},
	}
	for _, c := range cases {
		n := startGraceWorld(t)
		tokens := map[string]string{"g1": n.registerClaim(claimOf("g1", c.ghostProject))}
		for _, id := range []string{"c1", "d1", "e1"} {
			tokens[id] = n.registerClaim(claimOf(id, "y"))
		}
		n.keepAliveEach(tokens)
		nav := n.startNavigator(selectionInstance, "g1", "c1", "d1", "e1")
		for count := 0; count < c.presses; count++ {
			nav.press("j")
		}
		n.waitStatus(selectionInstance, "selected", "g1")
		n.letGo("g1")
		n.waitForgotten("g1")
		n.waitStatus(selectionInstance, "gone", "g1")
		nav.press("p")
		n.waitFilter(selectionInstance, "y")
		nav.press("j")
		n.waitStatus(selectionInstance, "selected", c.want)
	}
}
