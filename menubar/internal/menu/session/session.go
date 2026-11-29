package session

import (
	"errors"
	"sync"

	"github.com/8thlight-daveloper/landline/menubar/internal/agentsview"
	"github.com/8thlight-daveloper/landline/menubar/internal/buildinfo"
	"github.com/8thlight-daveloper/landline/menubar/internal/hubclient"
	"github.com/8thlight-daveloper/landline/menubar/internal/menu/model"
)

type Source interface {
	Agents() ([]hubclient.Agent, error)
	Build() (hubclient.Build, bool, error)
	Address() string
}

type Observed struct {
	Address         string
	Reachable       bool
	KeyRefusal      string
	RefusalReason   string
	ClockDifference int64
	Credential      string
	LogExists       bool
	Failure         string
	NoCredential    bool
	Agents          []agentsview.Row
	Switchboard     model.Switchboard
	LandlineFound   bool
}

type credentialDigester interface{ CredentialDigest() string }

func Observe(source Source, landlineFound bool) Observed {
	observed := Observed{LandlineFound: landlineFound}
	agents, err := source.Agents()
	observed.Address = source.Address()
	var refusal hubclient.KeyRefusal
	if errors.As(err, &refusal) {
		observed.KeyRefusal = refusal.Text
		observed.RefusalReason, observed.ClockDifference = refusal.Reason, refusal.ClockDifference
	}
	if digester, ok := source.(credentialDigester); ok {
		observed.Credential = digester.CredentialDigest()
	}
	observed.Failure = failureShownInTheStateLine(err)
	observed.NoCredential = errors.Is(err, hubclient.ErrNoSecret)
	if err != nil {
		return observed
	}
	build, known, err := source.Build()
	var redirect hubclient.RedirectError
	if errors.As(err, &redirect) {
		observed.Failure = redirect.Error()
		return observed
	}
	observed.Reachable = true
	observed.Agents = agentsview.Build(agents)
	if err == nil && known {
		observed.Switchboard = model.Switchboard{
			Known: true,
			Build: buildinfo.Clean(buildinfo.Build{Version: build.Version, Commit: build.Commit}),
		}
	}
	return observed
}

type Session struct {
	mu       sync.Mutex
	address  string
	app      buildinfo.Build
	observed Observed
	busy     bool
	notice   string
	skip     bool
	local    bool
	isLocal  func(string) bool
	notices  Notices
	notifier Notifier
}

func (s *Session) SetNotifier(notifier Notifier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifier = notifier
}

func New(address string, app buildinfo.Build) *Session {
	return &Session{address: address, app: app, isLocal: thisMachinesRemembered()}
}

func (s *Session) Apply(observed Observed) {
	s.mu.Lock()
	address := s.address
	s.mu.Unlock()
	if observed.Address != "" {
		address = observed.Address
	}
	local := s.isLocal(address)
	s.mu.Lock()
	notifier, shown := s.applyLocked(observed, address, local)
	s.mu.Unlock()
	for _, notification := range shown {
		if notifier != nil {
			notifier.Show(notification)
		}
	}
}

func (s *Session) applyLocked(observed Observed, address string, local bool) (Notifier, []Notification) {
	var shown []Notification
	s.notices, shown = s.notices.Poll(observed)
	s.address, s.observed, s.local = address, observed, local
	switch {
	case s.skip:
		s.skip = false
	case observed.KeyRefusal != "":
		s.notice = observed.KeyRefusal
	case observed.Reachable:
		s.notice = ""
	}
	return s.notifier, shown
}

func (s *Session) Notify(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notice, s.skip = text, true
}

func failureShownInTheStateLine(err error) string {
	var problem hubclient.CredentialProblem
	var redirect hubclient.RedirectError
	switch {
	case errors.As(err, &problem):
		return problem.Text
	case errors.As(err, &redirect):
		return redirect.Error()
	}
	return ""
}

func (s *Session) NotifyFailure(text string) {
	s.mu.Lock()
	notifier := s.notifier
	noCredential := s.observed.NoCredential
	if noCredential {
		text = model.NoCredentialLine
	}
	s.notice, s.skip = text, true
	s.mu.Unlock()
	if noCredential && notifier != nil {
		notifier.Show(Notification{Title: notificationTitle, Body: hubclient.ErrNoSecret.Error()})
	}
}

func (s *Session) Start() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return false
	}
	s.busy = true
	return true
}

func (s *Session) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
}

func (s *Session) Menu() model.Menu {
	s.mu.Lock()
	defer s.mu.Unlock()
	return model.Build(model.Input{
		Address: s.address, Local: s.local, Reachable: s.observed.Reachable, Agents: s.observed.Agents,
		Switchboard: s.observed.Switchboard, App: s.app, LandlineFound: s.observed.LandlineFound,
		Busy: s.busy, LogExists: s.observed.LogExists, Notice: s.notice, Failure: s.observed.Failure, NoCredential: s.observed.NoCredential,
	})
}
