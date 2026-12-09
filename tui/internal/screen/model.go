package screen

import (
	"fmt"
	"strings"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/agentsview"
	"github.com/8thlight-daveloper/landline/tui/internal/clean"
	"github.com/8thlight-daveloper/landline/tui/internal/hubclient"
	"github.com/8thlight-daveloper/landline/tui/internal/pacing"
	"github.com/8thlight-daveloper/landline/tui/internal/selection"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const (
	defaultWidth            = 80
	refreshingMarker        = "refreshing..."
	noticeAlreadyRefreshing = "already refreshing"
)

type Fetch func() ([]hubclient.Agent, error)

type snapshotMsg struct {
	agents []hubclient.Agent
	err    error
	at     time.Time
	took   time.Duration
}

type tickMsg struct{ generation int }

type Model struct {
	hub        string
	interval   time.Duration
	fetch      Fetch
	now        func() time.Time
	view       *agentsview.View
	err        error
	refreshed  time.Time
	fetching   bool
	notice     string
	generation int
	nextWait   time.Duration
	width      int
	height     int
	store      *selection.Store
}

func New(hub string, interval time.Duration, fetch Fetch, now func() time.Time) Model {
	return Model{hub: hub, interval: interval, fetch: fetch, now: now, fetching: true, nextWait: interval, width: defaultWidth}
}

func NewNavigator(hub string, interval time.Duration, fetch Fetch, now func() time.Time, store *selection.Store) Model {
	model := New(hub, interval, fetch, now)
	model.store = store
	return model
}

func (m Model) Init() tea.Cmd { return m.fetchCmd() }

func (m Model) fetchCmd() tea.Cmd {
	return func() tea.Msg {
		var agents []hubclient.Agent
		var err error
		took := pacing.Measure(m.now, func() { agents, err = m.fetch() })
		return snapshotMsg{agents: agents, err: err, at: m.now(), took: took}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "j", "down", "k", "up", "p":
			m.navigate(msg.String())
		case "r":
			if m.fetching {
				m.notice = noticeAlreadyRefreshing
				return m, nil
			}
			m.fetching = true
			m.generation++
			return m, m.fetchCmd()
		}
	case snapshotMsg:
		m.fetching = false
		m.notice = ""
		m.generation++
		if msg.err != nil {
			m.err = msg.err
		} else {
			m.err = nil
			view := agentsview.Build(m.hub, msg.at, msg.agents)
			m.view = &view
			m.refreshed = msg.at
		}
		m.nextWait = pacing.NextWait(m.interval, msg.took)
		m.record(msg)
		generation := m.generation
		return m, tea.Tick(m.nextWait, func(time.Time) tea.Msg { return tickMsg{generation} })
	case tickMsg:
		if msg.generation == m.generation && !m.fetching {
			m.fetching = true
			return m, m.fetchCmd()
		}
	}
	return m, nil
}

func (m Model) navigate(key string) {
	if m.store == nil {
		return
	}
	switch key {
	case "j", "down":
		m.store.Update(func(t selection.Tracker) selection.Tracker { return t.Moved(selection.Next, m.now()) })
	case "k", "up":
		m.store.Update(func(t selection.Tracker) selection.Tracker { return t.Moved(selection.Previous, m.now()) })
	case "p":
		m.store.Update(selection.Tracker.NextFilter)
	}
}

func (m Model) record(msg snapshotMsg) {
	if m.store == nil {
		return
	}
	m.store.Update(func(t selection.Tracker) selection.Tracker {
		if msg.err == nil {
			t = t.WithSnapshot(m.view.Agents, msg.at)
		}
		return t.WithWait(m.nextWait)
	})
}

func (m Model) View() string {
	width := m.width
	body := m.body(width)
	options := m.footerOptions(width)
	footer := options[0]
	if m.height > 0 {
		body, footer = fitHeight(body, options, m.height, m.selectedLine())
	}
	lines := append(body, footer...)
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, max(width, 0), "…")
	}
	return strings.Join(lines, "\n")
}

func (m Model) footerOptions(width int) [][]string {
	status := m.status(width)
	keys := "q quit  r refresh"
	if m.store != nil {
		keys = "q quit  r refresh  j/k move  p project"
	}
	options := [][]string{{"", status, keys}, {status, keys}, {status}}
	if m.view != nil && len(m.view.Agents) > 0 {
		options = append([][]string{{"", legend(), status, keys}}, options...)
	}
	return options
}

func (m Model) body(width int) []string {
	switch {
	case m.view == nil && m.err == nil:
		return []string{"Loading the agent list..."}
	case m.view == nil:
		return []string{"No agent list yet."}
	case m.store != nil:
		return m.navigatorBody(width)
	case len(m.view.Agents) == 0:
		return []string{"No agents are registered with this server."}
	}
	return table(m.view.Agents, width, m.err != nil)
}

func (m Model) navigatorBody(width int) []string {
	tracker := m.store.Tracker()
	entries := tracker.Display()
	if len(entries) == 0 && len(m.view.Agents) == 0 {
		return []string{"No agents are registered with this server."}
	}
	if len(entries) == 0 {
		return []string{"No agent has this project."}
	}
	return marked(entries, width, m.err != nil)
}

func (m Model) navigatorNotes() []string {
	if m.store == nil {
		return nil
	}
	tracker := m.store.Tracker()
	var notes []string
	if project, on := tracker.Filter(); on {
		notes = append(notes, "project "+clean.Text(project))
	}
	if id, hidden := tracker.HiddenSelection(); hidden {
		notes = append(notes, "selected "+clean.Text(id)+" is hidden by the project")
	}
	return notes
}

func (m Model) selectedLine() int {
	if m.store == nil || m.view == nil {
		return -1
	}
	for i, entry := range m.store.Tracker().Display() {
		if entry.Selected {
			return i + 1
		}
	}
	return -1
}

func fitHeight(body []string, options [][]string, height, anchor int) ([]string, []string) {
	var room int
	var footer []string
	for _, option := range options {
		room = height - len(option)
		footer = option
		if len(body) <= room || room >= 3 {
			break
		}
	}
	if len(body) <= room {
		return body, footer
	}
	switch {
	case room <= 0:
		return nil, footer
	case room == 1:
		return body[:1], footer
	}
	shown := room - 2
	hidden := len(body) - 1 - shown
	first := 1
	if anchor >= 1+shown {
		first = min(anchor-shown+1, len(body)-shown)
	}
	window := append([]string{body[0]}, body[first:first+shown]...)
	return append(window, fmt.Sprintf("+%d more", hidden)), footer
}

func (m Model) status(width int) string {
	refreshed := "never"
	if !m.refreshed.IsZero() {
		refreshed = m.refreshed.Format("15:04:05")
	}
	hub := "server " + clean.Text(m.hub)
	lead := []string{}
	plainLead := []string{}
	if m.err != nil {
		text := "error: " + clean.Text(m.err.Error())
		lead = append(lead, errorStyle.Render(text))
		plainLead = append(plainLead, text)
	}
	for _, note := range m.navigatorNotes() {
		lead = append(lead, note)
		plainLead = append(plainLead, note)
	}
	switch {
	case m.notice != "":
		lead = append(lead, m.notice)
		plainLead = append(plainLead, m.notice)
	case m.fetching:
		lead = append(lead, refreshingMarker)
		plainLead = append(plainLead, refreshingMarker)
	}
	tiers := [][]string{
		{hub, "refreshed " + refreshed},
		{hub, refreshed},
		{refreshed},
		{},
	}
	for i, tier := range tiers {
		plain := strings.Join(append(append([]string{}, plainLead...), tier...), " | ")
		if ansi.StringWidth(plain) <= width || i == len(tiers)-1 {
			return strings.Join(append(append([]string{}, lead...), tier...), " | ")
		}
	}
	return ""
}
