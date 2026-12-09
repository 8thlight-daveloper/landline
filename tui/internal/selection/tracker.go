package selection

import (
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/agentsview"
)

type Status string

const (
	None     Status = "none"
	Selected Status = "selected"
	Gone     Status = "gone"
	Changed  Status = "changed"
	Stale    Status = "stale"
)

type Direction int

const (
	Next Direction = iota
	Previous
)

const (
	staleAfterWaits = 2
	identityClaim   = "unverified"
	GoneMarker      = "gone"
)

type identity struct {
	host, harness, session, folder, branch, worktree string
}

func identityOf(row agentsview.Row) identity {
	return identity{row.Host, row.Harness, row.Session, row.Folder, row.Branch, row.Worktree}
}

type Entry struct {
	Row      agentsview.Row
	Selected bool
	Ghost    bool
}

type Tracker struct {
	rows         []agentsview.Row
	haveSnapshot bool
	arrived      time.Time
	wait         time.Duration
	filter       *string
	chosen       bool
	current      agentsview.Row
	baseline     identity
	gone         bool
	changed      bool
}

func NewTracker(project string) Tracker {
	if project == "" {
		return Tracker{}
	}
	return Tracker{filter: &project}
}

func (t Tracker) WithSnapshot(rows []agentsview.Row, at time.Time) Tracker {
	t.rows, t.haveSnapshot, t.arrived = rows, true, at
	if !t.chosen || t.gone {
		return t
	}
	row, found := find(rows, t.current.ID)
	if !found {
		t.gone = true
		return t
	}
	t.current = row
	if identityOf(row) != t.baseline {
		t.changed = true
	}
	return t
}

func (t Tracker) WithWait(wait time.Duration) Tracker {
	t.wait = wait
	return t
}

func (t Tracker) Stale(now time.Time) bool {
	return !t.haveSnapshot || now.Sub(t.arrived) > staleAfterWaits*t.wait
}

func (t Tracker) Status(now time.Time) Status {
	switch {
	case !t.chosen:
		return None
	case t.gone:
		return Gone
	case t.changed:
		return Changed
	case t.Stale(now):
		return Stale
	}
	return Selected
}

func (t Tracker) Filter() (string, bool) {
	if t.filter == nil {
		return "", false
	}
	return *t.filter, true
}

func (t Tracker) NextFilter() Tracker {
	projects := t.projects()
	t.filter = nextProject(t.filter, projects)
	return t
}

func nextProject(current *string, projects []string) *string {
	if current == nil {
		if len(projects) == 0 {
			return nil
		}
		return &projects[0]
	}
	for i, project := range projects {
		if project == *current && i+1 < len(projects) {
			return &projects[i+1]
		}
	}
	return nil
}

func (t Tracker) projects() []string {
	var projects []string
	seen := map[string]bool{}
	for _, row := range t.rows {
		if row.Project != "" && !seen[row.Project] {
			seen[row.Project] = true
			projects = append(projects, row.Project)
		}
	}
	return projects
}

func (t Tracker) Visible() []agentsview.Row {
	var visible []agentsview.Row
	for _, row := range t.rows {
		if t.shows(row) {
			visible = append(visible, row)
		}
	}
	return visible
}

func (t Tracker) shows(row agentsview.Row) bool {
	return t.filter == nil || row.Project == *t.filter
}

func (t Tracker) HiddenSelection() (string, bool) {
	if !t.chosen || t.gone {
		return "", false
	}
	_, shown := find(t.Visible(), t.current.ID)
	return t.current.ID, !shown
}

func (t Tracker) Display() []Entry {
	visible := t.Visible()
	entries := make([]Entry, 0, len(visible)+1)
	for _, row := range visible {
		entries = append(entries, Entry{Row: row, Selected: t.chosen && !t.gone && row.ID == t.current.ID})
	}
	if !t.gone || !t.shows(t.current) {
		return entries
	}
	at := t.ghostPosition(visible)
	ghost := Entry{Row: t.current, Selected: true, Ghost: true}
	return append(entries[:at], append([]Entry{ghost}, entries[at:]...)...)
}

func (t Tracker) Moved(direction Direction, now time.Time) Tracker {
	visible := t.Visible()
	if t.Stale(now) || len(visible) == 0 {
		return t
	}
	return t.landedOn(t.target(direction, visible))
}

func (t Tracker) target(direction Direction, visible []agentsview.Row) agentsview.Row {
	last := len(visible) - 1
	switch {
	case !t.chosen:
		return visible[0]
	case t.gone:
		return ghostTarget(direction, visible, t.ghostPosition(visible))
	}
	at := indexOf(visible, t.current.ID)
	switch {
	case at < 0 && direction == Next:
		return visible[0]
	case at < 0:
		return visible[last]
	case direction == Next:
		return visible[min(at+1, last)]
	}
	return visible[max(at-1, 0)]
}

func ghostTarget(direction Direction, visible []agentsview.Row, at int) agentsview.Row {
	if direction == Next {
		return visible[min(at, len(visible)-1)]
	}
	return visible[max(at-1, 0)]
}

func (t Tracker) ghostPosition(visible []agentsview.Row) int {
	position := 0
	for _, row := range visible {
		if agentsview.Before(row, t.current) {
			position++
		}
	}
	return position
}

func (t Tracker) landedOn(row agentsview.Row) Tracker {
	t.chosen, t.current, t.baseline = true, row, identityOf(row)
	t.gone, t.changed = false, false
	return t
}

func find(rows []agentsview.Row, id string) (agentsview.Row, bool) {
	if at := indexOf(rows, id); at >= 0 {
		return rows[at], true
	}
	return agentsview.Row{}, false
}

func indexOf(rows []agentsview.Row, id string) int {
	for i, row := range rows {
		if row.ID == id {
			return i
		}
	}
	return -1
}
