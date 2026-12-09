package selection

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/agentsview"
	"github.com/8thlight-daveloper/landline/tui/internal/pacing"
)

var epoch = time.Date(2026, 12, 7, 21, 30, 0, 0, time.UTC)

func row(id, project string) agentsview.Row {
	return agentsview.Row{ID: id, Project: project, Host: "devbox", Harness: "claude-code", Session: "s-" + id, State: agentsview.Disconnected}
}

func fresh(project string, rows ...agentsview.Row) Tracker {
	return NewTracker(project).WithSnapshot(rows, epoch).WithWait(2 * time.Second)
}

func selectedOn(t *testing.T, tracker Tracker, id string) Tracker {
	t.Helper()
	for range 10 {
		if tracker.chosen && tracker.current.ID == id {
			return tracker
		}
		tracker = tracker.Moved(Next, epoch)
	}
	t.Fatalf("could not select %s", id)
	return tracker
}

func TestASnapshotAtExactlyTwoWaitsIsFreshAndOneNanosecondMoreIsStale(t *testing.T) {
	tracker := fresh("", row("a1", "")).WithWait(3 * time.Second)
	tracker = selectedOn(t, tracker, "a1")
	for _, c := range []struct {
		age  time.Duration
		want Status
	}{
		{0, Selected}, {6*time.Second - 1, Selected}, {6 * time.Second, Selected}, {6*time.Second + 1, Stale}, {time.Hour, Stale},
	} {
		if got := tracker.Status(epoch.Add(c.age)); got != c.want {
			t.Errorf("age %s: %s, want %s", c.age, got, c.want)
		}
	}
}

func TestAnAttemptThatTookLongerThanTheIntervalDoublesTheWaitAndSoTheFreshnessWindow(t *testing.T) {
	interval := 2 * time.Second
	tracker := selectedOn(t, fresh("", row("a1", "")), "a1")
	tracker = tracker.WithWait(pacing.NextWait(interval, 3*time.Second))
	if got := tracker.Status(epoch.Add(12 * time.Second)); got != Selected {
		t.Errorf("12 s after a 3 s attempt: %s", got)
	}
	if got := tracker.Status(epoch.Add(12*time.Second + 1)); got != Stale {
		t.Errorf("just past 12 s: %s", got)
	}
}

func TestAFailedAttemptChangesTheWaitAndNeverTheSnapshotTime(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", "")), "a1").WithWait(10 * time.Second)
	if got := tracker.Status(epoch.Add(20 * time.Second)); got != Selected {
		t.Errorf("%s", got)
	}
}

func TestWithNoSnapshotTheSelectionIsNoneAndAMoveKeyIsIgnored(t *testing.T) {
	tracker := NewTracker("").WithWait(time.Second)
	if tracker.Status(epoch) != None {
		t.Error("not none")
	}
	if moved := tracker.Moved(Next, epoch); moved.chosen {
		t.Error("a move key selected with no snapshot")
	}
	if !tracker.Stale(epoch) {
		t.Error("no snapshot is stale outright")
	}
}

func TestAMoveKeyIsIgnoredWhileTheSnapshotIsMoreThanTwoWaitsOldEvenForAGoneSelection(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", ""), row("b1", "")), "a1")
	later := epoch.Add(4*time.Second + 1)
	if moved := tracker.Moved(Next, later); moved.current.ID != "a1" {
		t.Error("a move key landed on old rows")
	}
	if moved := tracker.Moved(Next, epoch.Add(4*time.Second)); moved.current.ID != "b1" {
		t.Error("a move key at exactly two waits was ignored")
	}
	gone := tracker.WithSnapshot([]agentsview.Row{row("b1", "")}, epoch)
	if moved := gone.Moved(Next, later); moved.Status(epoch) != Gone {
		t.Error("a move key cleared gone on a stale snapshot")
	}
}

func TestTheFirstMoveKeySelectsTheFirstRowForEitherDirectionAndStopsAtTheEnds(t *testing.T) {
	for _, direction := range []Direction{Next, Previous} {
		tracker := fresh("", row("a1", ""), row("b1", "")).Moved(direction, epoch)
		if tracker.current.ID != "a1" {
			t.Errorf("direction %d selected %s", direction, tracker.current.ID)
		}
	}
	tracker := fresh("", row("a1", ""), row("b1", ""))
	tracker = tracker.Moved(Next, epoch).Moved(Next, epoch).Moved(Next, epoch)
	if tracker.current.ID != "b1" {
		t.Errorf("wrapped to %s", tracker.current.ID)
	}
	tracker = tracker.Moved(Previous, epoch).Moved(Previous, epoch)
	if tracker.current.ID != "a1" {
		t.Errorf("wrapped to %s", tracker.current.ID)
	}
}

func TestAMoveKeyWithNoVisibleRowChangesNothing(t *testing.T) {
	tracker := fresh("nothing", row("a1", "team")).Moved(Next, epoch)
	if tracker.chosen {
		t.Error("selected a hidden row")
	}
}

func TestTheFilterCyclesAllThenEachProjectInListOrderThenAllAndFromAProjectWithNoRowGoesToAll(t *testing.T) {
	tracker := fresh("", row("a1", "x"), row("b1", "y"), row("c1", ""))
	var seen []string
	for range 4 {
		tracker = tracker.NextFilter()
		project, on := tracker.Filter()
		if !on {
			project = "<all>"
		}
		seen = append(seen, project)
	}
	if strings.Join(seen, ",") != "x,y,<all>,x" {
		t.Errorf("%v", seen)
	}
	if _, on := fresh("missing", row("a1", "x")).NextFilter().Filter(); on {
		t.Error("a project with no row did not go to all")
	}
	if _, on := fresh("", row("a1", "")).NextFilter().Filter(); on {
		t.Error("with no project the cycle stays on all")
	}
}

func TestTheFilterNeverMovesTheSelectionAndAHiddenSelectionStaysReportedWithTheNextMoveKeyPickingAVisibleRow(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", "x"), row("b1", "y"), row("c1", "y")), "a1")
	tracker = tracker.NextFilter().NextFilter()
	if project, _ := tracker.Filter(); project != "y" {
		t.Fatal(project)
	}
	if id, hidden := tracker.HiddenSelection(); !hidden || id != "a1" || tracker.Status(epoch) != Selected {
		t.Errorf("hidden %v %s", hidden, id)
	}
	if got := tracker.Moved(Next, epoch).current.ID; got != "b1" {
		t.Errorf("next picked %s", got)
	}
	if got := tracker.Moved(Previous, epoch).current.ID; got != "c1" {
		t.Errorf("previous picked %s", got)
	}
}

func TestAnIdentityFieldChangeLatchesChangedUntilAMoveKeyLandsAndTheProjectIsNotCompared(t *testing.T) {
	original := row("a1", "team")
	tracker := selectedOn(t, fresh("", original, row("b1", "team")), "a1")
	moved := original
	moved.Project = "elsewhere"
	if got := tracker.WithSnapshot([]agentsview.Row{moved, row("b1", "team")}, epoch).Status(epoch); got != Selected {
		t.Errorf("a new project made it %s", got)
	}
	for name, edit := range map[string]func(*agentsview.Row){
		"host": func(r *agentsview.Row) { r.Host = "x" }, "harness": func(r *agentsview.Row) { r.Harness = "x" },
		"session": func(r *agentsview.Row) { r.Session = "x" }, "folder": func(r *agentsview.Row) { r.Folder = "x" },
		"branch": func(r *agentsview.Row) { r.Branch = "x" }, "worktree": func(r *agentsview.Row) { r.Worktree = "x" },
	} {
		edited := original
		edit(&edited)
		changed := tracker.WithSnapshot([]agentsview.Row{edited, row("b1", "team")}, epoch)
		if changed.Status(epoch) != Changed {
			t.Errorf("%s did not change the status", name)
		}
		restored := changed.WithSnapshot([]agentsview.Row{original, row("b1", "team")}, epoch)
		if restored.Status(epoch) != Changed {
			t.Errorf("%s: changing back cleared changed", name)
		}
		if landed := restored.Moved(Previous, epoch); landed.Status(epoch) != Selected {
			t.Errorf("%s: a move key onto the row did not clear changed", name)
		}
	}
}

func TestAMoveKeyThatStopsOnTheSameRowClearsChangedAndTakesTheCurrentValuesAsTheBaseline(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", "")), "a1")
	edited := row("a1", "")
	edited.Host = "otherbox"
	changed := tracker.WithSnapshot([]agentsview.Row{edited}, epoch)
	landed := changed.Moved(Next, epoch)
	if landed.Status(epoch) != Selected || landed.current.Host != "otherbox" {
		t.Errorf("%s %s", landed.Status(epoch), landed.current.Host)
	}
	if again := landed.WithSnapshot([]agentsview.Row{edited}, epoch); again.Status(epoch) != Selected {
		t.Error("the new baseline did not hold")
	}
}

func TestGoneKeepsTheLastValuesStaysEvenWhenTheIdReturnsAndOutranksChanged(t *testing.T) {
	original := row("a1", "team")
	tracker := selectedOn(t, fresh("", original, row("b1", "team")), "a1")
	edited := original
	edited.Host = "otherbox"
	tracker = tracker.WithSnapshot([]agentsview.Row{edited, row("b1", "team")}, epoch)
	gone := tracker.WithSnapshot([]agentsview.Row{row("b1", "team")}, epoch)
	if gone.Status(epoch) != Gone || gone.current.Host != "otherbox" {
		t.Errorf("%s %+v", gone.Status(epoch), gone.current)
	}
	back := gone.WithSnapshot([]agentsview.Row{original, row("b1", "team")}, epoch)
	if back.Status(epoch) != Gone || back.current.Host != "otherbox" {
		t.Errorf("the id returning changed a gone selection: %s", back.Status(epoch))
	}
	if reply := back.Reply("rex-1", "s", epoch); reply.State != nil || reply.ID == nil || *reply.ID != "a1" {
		t.Errorf("%+v", reply)
	}
}

func TestANextMoveFromAGhostFollowsItsSortPositionAndFallsBackToTheOtherSideAtAnEnd(t *testing.T) {
	cases := []struct {
		ghost     string
		direction Direction
		want      string
	}{
		{"b1", Next, "c1"}, {"b1", Previous, "a1"}, {"c1", Next, "b1"}, {"a1", Previous, "b1"},
	}
	for _, c := range cases {
		all := []agentsview.Row{row("a1", "team"), row("b1", "team"), row("c1", "team")}
		tracker := selectedOn(t, fresh("", all...), c.ghost)
		var rest []agentsview.Row
		for _, r := range all {
			if r.ID != c.ghost {
				rest = append(rest, r)
			}
		}
		gone := tracker.WithSnapshot(rest, epoch)
		if got := gone.Moved(c.direction, epoch); got.current.ID != c.want || got.Status(epoch) != Selected {
			t.Errorf("ghost %s direction %d: %s", c.ghost, c.direction, got.current.ID)
		}
	}
}

func TestAGhostWithNoOtherVisibleRowStaysGoneAndALiveRowOfTheSameIdIsAnOrdinaryTarget(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", "")), "a1")
	gone := tracker.WithSnapshot(nil, epoch)
	if got := gone.Moved(Next, epoch).Moved(Previous, epoch); got.Status(epoch) != Gone {
		t.Errorf("%s", got.Status(epoch))
	}
	returned := row("a1", "zz")
	returned.Host = "otherbox"
	back := gone.WithSnapshot([]agentsview.Row{returned}, epoch)
	landed := back.Moved(Next, epoch)
	if landed.Status(epoch) != Selected || landed.current.Host != "otherbox" {
		t.Errorf("%s %+v", landed.Status(epoch), landed.current)
	}
}

func TestAGhostHiddenByTheFilterStillSortsWhereItWasAndFollowsTheFilterOnScreen(t *testing.T) {
	ghostRow := row("g1", "zz")
	visible := []agentsview.Row{row("c1", "y"), row("d1", "y"), row("e1", "y")}
	tracker := selectedOn(t, fresh("", append([]agentsview.Row{ghostRow}, visible...)...), "g1")
	gone := tracker.WithSnapshot(visible, epoch)
	gone.filter = ptr("y")
	if got := gone.Moved(Next, epoch).current.ID; got != "e1" {
		t.Errorf("a ghost sorting after the visible rows: next picked %s", got)
	}
	for _, entry := range gone.Display() {
		if entry.Ghost {
			t.Error("a ghost outside the filter shows")
		}
	}
	gone.filter = nil
	ghosts := 0
	for _, entry := range gone.Display() {
		if entry.Ghost {
			ghosts++
			if !entry.Selected {
				t.Error("the ghost is not selected")
			}
		}
	}
	if ghosts != 1 {
		t.Errorf("%d ghosts", ghosts)
	}
}

func TestAGhostsProjectDoesNotAddAProjectToTheCycle(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", "team"), row("g1", "zsolo")), "g1")
	gone := tracker.WithSnapshot([]agentsview.Row{row("a1", "team")}, epoch)
	var seen []string
	for range 3 {
		gone = gone.NextFilter()
		project, _ := gone.Filter()
		seen = append(seen, project)
	}
	if strings.Join(seen, ",") != "team,,team" {
		t.Errorf("%v", seen)
	}
}

func TestTheReplyHoldsOnlyTheListedFieldsAndNeverASessionOrAToken(t *testing.T) {
	tracker := selectedOn(t, fresh("team", row("a1", "team")), "a1")
	raw, err := json.Marshal(tracker.Reply("rex-1", "127.0.0.1:7777", epoch))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"status":"selected","instance":"rex-1","filter":"team","server":"127.0.0.1:7777","snapshot_at":"2026-12-07T21:30:00Z","identity":"unverified","id":"a1","host":"devbox","harness":"claude-code","project":"team","state":"disconnected"}`
	if string(raw) != want {
		t.Errorf("%s", raw)
	}
	none, _ := json.Marshal(NewTracker("").Reply("rex-1", "s", epoch))
	if string(none) != `{"status":"none","instance":"rex-1","filter":null,"server":"s"}` {
		t.Errorf("%s", none)
	}
	empty := selectedOn(t, fresh("", row("a2", "")), "a2").Reply("rex-1", "s", epoch)
	if empty.Project == nil || *empty.Project != "" {
		t.Error("an agent with no project carries an empty project")
	}
}

func TestStalePrecedesNothingAndFollowsGoneAndChanged(t *testing.T) {
	tracker := selectedOn(t, fresh("", row("a1", "")), "a1")
	if tracker.Status(epoch.Add(time.Hour)) != Stale {
		t.Error("stale")
	}
	changedRow := row("a1", "")
	changedRow.Host = "x"
	changed := tracker.WithSnapshot([]agentsview.Row{changedRow}, epoch)
	if changed.Status(epoch.Add(time.Hour)) != Changed {
		t.Error("changed outranks stale")
	}
	if tracker.WithSnapshot(nil, epoch).Status(epoch.Add(time.Hour)) != Gone {
		t.Error("gone outranks stale")
	}
	if NewTracker("").Status(epoch.Add(time.Hour)) != None {
		t.Error("none outranks stale")
	}
}

func ptr(text string) *string { return &text }
