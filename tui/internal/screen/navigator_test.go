package screen

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/hubclient"
	"github.com/8thlight-daveloper/landline/tui/internal/selection"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

const reverseOn = "\x1b[7m"

func navigatorModel(project string) (Model, *selection.Store) {
	store := selection.NewStore(selection.NewTracker(project))
	fetch := func() ([]hubclient.Agent, error) { return nil, nil }
	model := NewNavigator("http://hub:1", 2*time.Second, fetch, func() time.Time { return clock }, store)
	model, _ = send(model, tea.WindowSizeMsg{Width: 120, Height: 20})
	return model, store
}

func agentsOf(projects map[string]string) []hubclient.Agent {
	var agents []hubclient.Agent
	for _, id := range []string{"a1", "b1", "c1"} {
		if project, ok := projects[id]; ok {
			agents = append(agents, hubclient.Agent{ID: id, Project: project, Host: "devbox", Harness: "claude-code", Session: "s-" + id})
		}
	}
	return agents
}

func snapshot(model Model, projects map[string]string) Model {
	next, _ := send(model, snapshotMsg{agents: agentsOf(projects), at: clock, took: 10 * time.Millisecond})
	return next
}

func reverseLines(view string) []string {
	var lines []string
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, reverseOn) {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestTheNavigatorShowsNoReverseVideoUntilAMoveKeyAndThenOnlyTheSelectedRow(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	model, _ := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x", "b1": "x"})
	if got := reverseLines(model.View()); len(got) != 0 {
		t.Fatalf("reverse video before a move key: %q", got)
	}
	model, _ = send(model, key("j"))
	model, _ = send(model, key("j"))
	got := reverseLines(model.View())
	if len(got) != 1 || !strings.Contains(got[0], "b1") {
		t.Errorf("%q", got)
	}
}

func TestTheNavigatorShowsAGhostRowWithGoneInItsStateAndKeepsReverseVideoOnIt(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	model, _ := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x", "b1": "x", "c1": "x"})
	model, _ = send(model, key("j"))
	model, _ = send(model, key("j"))
	model = snapshot(model, map[string]string{"a1": "x", "c1": "x"})
	got := reverseLines(model.View())
	if len(got) != 1 || !strings.Contains(got[0], "b1") || !strings.Contains(got[0], "gone") {
		t.Errorf("the ghost row: %q", got)
	}
	model = snapshot(model, map[string]string{"a1": "x", "b1": "x", "c1": "x"})
	for _, line := range strings.Split(model.View(), "\n") {
		if strings.Contains(line, "b1") && !strings.Contains(line, "gone") && strings.Contains(line, reverseOn) {
			t.Errorf("the live row of a returned id is in reverse video: %q", line)
		}
	}
}

func TestPChangesTheListAndTheStatusLineNamesAHiddenSelectionWithoutMovingIt(t *testing.T) {
	model, store := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x", "b1": "y"})
	model, _ = send(model, key("j"))
	model, _ = send(model, key("p"))
	model, _ = send(model, key("p"))
	view := model.View()
	if strings.Contains(view, "a1") && !strings.Contains(view, "hidden") {
		t.Errorf("the status line does not name the hidden selection:\n%s", view)
	}
	rows := rowLines(strings.Split(view, "\n"))
	if len(rows) != 1 || !strings.Contains(rows[0], "b1") {
		t.Errorf("the filter shows %q", rows)
	}
	if status := store.Tracker().Status(clock); status != selection.Selected {
		t.Errorf("p changed the selection to %s", status)
	}
	if !strings.Contains(view, "project y") {
		t.Errorf("the status line does not name the filter:\n%s", view)
	}
}

func TestAMoveKeyOnAStaleSnapshotDoesNothingAndRIsRefusedWhileAnAttemptRuns(t *testing.T) {
	model, store := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x", "b1": "x"})
	late := model
	late.now = func() time.Time { return clock.Add(time.Hour) }
	late, _ = send(late, key("j"))
	if status := store.Tracker().Status(clock); status != selection.None {
		t.Errorf("a move key landed on a stale snapshot: %s", status)
	}
	model, _ = send(model, key("r"))
	again, cmd := send(model, key("r"))
	if cmd != nil || !strings.Contains(again.View(), noticeAlreadyRefreshing) {
		t.Errorf("a second r while an attempt runs must be refused\n%s", again.View())
	}
}

func TestEachFinishedAttemptSetsTheWaitFromItsDurationSuccessOrFailure(t *testing.T) {
	model, store := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x"})
	model, _ = send(model, key("j"))
	model, _ = send(model, tea.Msg(snapshotMsg{err: errBoom, at: clock, took: 5 * time.Second}))
	if store.Tracker().Stale(clock.Add(20 * time.Second)) {
		t.Error("a 5 s failed attempt gives a 10 s wait, so 20 s is exactly 2 waits and still fresh")
	}
	if !store.Tracker().Stale(clock.Add(20*time.Second + 1)) {
		t.Error("just past 2 waits is stale")
	}
	if got := store.Tracker().Status(clock); got != selection.Selected {
		t.Errorf("a failed attempt marked the selection %s at once", got)
	}
}

var errBoom = errorString("boom")

type errorString string

func (e errorString) Error() string { return string(e) }

func TestTheGhostRowStaysWhenTheSnapshotHasNoRowsAtAll(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	model, _ := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x"})
	model, _ = send(model, key("j"))
	model = snapshot(model, map[string]string{})
	view := model.View()
	if strings.Contains(view, "No agents are registered") {
		t.Errorf("the ghost row is replaced by the empty notice: %q", view)
	}
	got := reverseLines(view)
	if len(got) != 1 || !strings.Contains(got[0], "a1") || !strings.Contains(got[0], "gone") {
		t.Errorf("the ghost row: %q", got)
	}
}

func TestTheEmptyNoticeShowsWhenNothingIsSelectedAndNoRowsExist(t *testing.T) {
	model, _ := navigatorModel("")
	model = snapshot(model, map[string]string{})
	if view := model.View(); !strings.Contains(view, "No agents are registered") {
		t.Errorf("%q", view)
	}
}

func TestTheGoneMarkerSurvivesNarrowWidths(t *testing.T) {
	for _, width := range []int{40, 30, 24, 20} {
		model, _ := navigatorModel("")
		model, _ = send(model, tea.WindowSizeMsg{Width: width, Height: 20})
		model = snapshot(model, map[string]string{"a1": "x"})
		model, _ = send(model, key("j"))
		model = snapshot(model, map[string]string{})
		if view := model.View(); !strings.Contains(view, "gone") {
			t.Errorf("width %d: %q", width, view)
		}
	}
}

func manyAgents(count int) []hubclient.Agent {
	agents := make([]hubclient.Agent, count)
	for i := range agents {
		id := fmt.Sprintf("r%02d", i)
		agents[i] = hubclient.Agent{ID: id, Project: "x", Host: "devbox", Harness: "claude-code", Session: "s-" + id}
	}
	return agents
}

func tallNavigator(height int) Model {
	model, _ := navigatorModel("")
	model, _ = send(model, tea.WindowSizeMsg{Width: 120, Height: height})
	next, _ := send(model, snapshotMsg{agents: manyAgents(30), at: clock, took: 10 * time.Millisecond})
	return next
}

func TestTheSelectedRowStaysOnScreenWhenTheListIsTallerThanTheScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	model := tallNavigator(10)
	for step := 1; step <= 25; step++ {
		model, _ = send(model, key("j"))
		view := model.View()
		if lines := strings.Split(view, "\n"); len(lines) > 10 {
			t.Fatalf("step %d: %d lines", step, len(lines))
		}
		got := reverseLines(view)
		if len(got) != 1 || !strings.Contains(got[0], fmt.Sprintf("r%02d", step-1)) {
			t.Fatalf("step %d: %q", step, got)
		}
	}
}

func TestTheGhostRowStaysOnScreenWhenTheListIsTallerThanTheScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	model := tallNavigator(10)
	for range 25 {
		model, _ = send(model, key("j"))
	}
	agents := manyAgents(30)
	model, _ = send(model, snapshotMsg{agents: append(agents[:24:24], agents[25:]...), at: clock, took: 10 * time.Millisecond})
	got := reverseLines(model.View())
	if len(got) != 1 || !strings.Contains(got[0], "r24") || !strings.Contains(got[0], "gone") {
		t.Errorf("%q", got)
	}
}

func TestAGhostHiddenByTheProjectIsNotShownAndTheProjectNoteStays(t *testing.T) {
	model, _ := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x", "b1": "y"})
	model, _ = send(model, key("j"))
	model = snapshot(model, map[string]string{"b1": "y"})
	model, _ = send(model, key("p"))
	view := model.View()
	if strings.Contains(view, "a1") || !strings.Contains(view, "project y") || !strings.Contains(view, "b1") {
		t.Errorf("%q", view)
	}
}

func TestAGhostThatMatchesTheProjectShowsWithItsNoteAtNarrowWidths(t *testing.T) {
	for _, width := range []int{80, 40, 30} {
		model, _ := navigatorModel("")
		model, _ = send(model, tea.WindowSizeMsg{Width: width, Height: 20})
		model = snapshot(model, map[string]string{"a1": "x", "b1": "y"})
		model, _ = send(model, key("j"))
		model, _ = send(model, key("p"))
		model = snapshot(model, map[string]string{})
		view := model.View()
		if !strings.Contains(view, "a1 gone") || !strings.Contains(view, "project x") {
			t.Errorf("width %d: %q", width, view)
		}
	}
}

func TestAGhostHiddenByTheProjectWithAnEmptySnapshotShowsTheEmptyNotice(t *testing.T) {
	model, _ := navigatorModel("")
	model = snapshot(model, map[string]string{"a1": "x", "b1": "y"})
	model, _ = send(model, key("j"))
	model, _ = send(model, key("p"))
	model, _ = send(model, key("p"))
	model = snapshot(model, map[string]string{})
	view := model.View()
	if !strings.Contains(view, "No agents are registered") || strings.Contains(view, "a1") {
		t.Errorf("%q", view)
	}
}
