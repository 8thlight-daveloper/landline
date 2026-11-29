package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	client "github.com/8thlight-daveloper/landline/internal/client/http"
	"github.com/8thlight-daveloper/landline/internal/model"
)

type Identity struct {
	Seed            string
	Folder          string
	Branch          string
	Worktree        string
	Harness         string
	HarnessVersion  string
	LandlineVersion string
	LandlineCommit  string
	LandlineDate    string
	Model           string
	Effort          string
	Project         string
}

type GitRunner func(dir string, args ...string) (string, error)

func DetectIdentity(env Env, dir string, git GitRunner) Identity {
	id := Identity{Folder: filepath.Base(dir)}
	id.Seed = id.Folder
	if branch, err := git(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil && branch != "HEAD" {
		id.Branch = branch
	}
	gitDir, errOne := git(dir, "rev-parse", "--git-dir")
	common, errTwo := git(dir, "rev-parse", "--git-common-dir")
	if errOne == nil && errTwo == nil && gitDir != common {
		if top, err := git(dir, "rev-parse", "--show-toplevel"); err == nil {
			id.Worktree = filepath.Base(top)
		}
	}
	id.Project = repositoryProject(dir, git)
	id.Effort = env.Getenv("CLAUDE_EFFORT")
	return id
}

const gitDirectoryName = ".git"

func repositoryProject(dir string, git GitRunner) string {
	common, err := git(dir, "rev-parse", "--git-common-dir")
	if err != nil || common == "" {
		return projectName(filepath.Base(dir))
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	common = filepath.Clean(common)
	if filepath.Base(common) == gitDirectoryName {
		return projectName(filepath.Base(filepath.Dir(common)))
	}
	return projectName(strings.TrimSuffix(filepath.Base(common), gitDirectoryName))
}

func projectName(base string) string {
	if base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

func (base Identity) With(over Identity) Identity {
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	return Identity{
		Seed: pick(over.Seed, base.Seed), Folder: pick(over.Folder, base.Folder), Branch: pick(over.Branch, base.Branch),
		Worktree: pick(over.Worktree, base.Worktree), Harness: pick(over.Harness, base.Harness),
		HarnessVersion:  pick(over.HarnessVersion, base.HarnessVersion),
		LandlineVersion: pick(over.LandlineVersion, base.LandlineVersion),
		LandlineCommit:  pick(over.LandlineCommit, base.LandlineCommit), LandlineDate: pick(over.LandlineDate, base.LandlineDate), Model: pick(over.Model, base.Model),
		Effort: pick(over.Effort, base.Effort), Project: pick(over.Project, base.Project),
	}
}

func EnvironmentIdentity(env Env) Identity {
	return Identity{
		Folder: env.Getenv("LANDLINE_FOLDER"), Model: env.Getenv("LANDLINE_MODEL"),
		Effort: env.Getenv("LANDLINE_EFFORT"), Project: env.Getenv("LANDLINE_PROJECT"),
	}
}

func HarnessFromClient(name, aiAgent string) string {
	switch {
	case name == "claude-code":
		return "claude-code"
	case name == "codex-mcp-client":
		return "codex"
	case name != "":
		return name
	case aiAgent != "":
		return strings.SplitN(aiAgent, "_", 2)[0]
	}
	return "mcp"
}

type Session struct {
	env                       Env
	base                      Env
	mu                        sync.Mutex
	identity                  Identity
	overrides                 Identity
	client                    *client.Client
	id                        string
	clientName, clientVersion string
	detect                    func() Identity
	detectIn                  func(dir string) Identity
	bridge                    *model.BridgeClaims
	registeredAgain           func(id string)
	pinned                    *pinnedHarness
}

type pinnedHarness struct{ harness, session string }

func NewSession(env Env, detect func() Identity, overrides Identity) *Session {
	return &Session{env: withConfig(env), base: env, detect: detect, overrides: overrides.With(EnvironmentIdentity(withConfig(env)))}
}

func NewHarnessSession(env Env, detect func() Identity, overrides Identity, harness, harnessSession string) *Session {
	s := NewSession(env, detect, overrides)
	s.pinned = &pinnedHarness{harness: harness, session: harnessSession}
	return s
}

func (s *Session) SetFolderDetector(detect func(dir string) Identity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detectIn = detect
}

func (s *Session) SetRegisteredAgain(tell func(id string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registeredAgain = tell
}

func (s *Session) SetClient(name, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clientName, s.clientVersion = name, version
}

func (s *Session) ID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id
}

func unreachable(err error) bool {
	var transport *net.OpError
	var lookup *net.DNSError
	return errors.As(err, &transport) || errors.As(err, &lookup)
}

type hubDownError struct {
	text  string
	cause error
}

func (e hubDownError) Error() string { return e.text }

func (e hubDownError) Unwrap() error { return e.cause }

type machineProblem struct{ cause error }

func (e machineProblem) Error() string { return e.cause.Error() }

func (e machineProblem) Unwrap() error { return e.cause }

func hubDown(err error, triedURL string) error {
	if unreachable(err) {
		return hubDownError{
			text:  fmt.Sprintf("the Landline switchboard is not running at %s. Run: landline server up", triedURL),
			cause: err,
		}
	}
	return err
}

func sessionFailure(err error) model.SessionFailure {
	var machine machineProblem
	var status *client.StatusError
	var down hubDownError
	var transport net.Error
	switch {
	case errors.As(err, &machine):
		return model.SessionMachineProblem
	case errors.As(err, &status):
		return model.SessionRefused
	case errors.As(err, &down), errors.As(err, &transport):
		return model.SessionUnreachable
	}
	return model.SessionRefused
}

func asSessionError(err error) error {
	if err == nil {
		return nil
	}
	return &model.SessionError{Failure: sessionFailure(err), Text: err.Error()}
}

func (s *Session) register() error {
	saved := withConfig(s.base)
	if saved.configProblem != nil {
		return machineProblem{saved.configProblem}
	}
	if saved.keyProblem != nil && saved.signer == nil && saved.processEnvironment("LANDLINE_SECRET") == "" {
		return machineProblem{saved.keyProblem}
	}
	url := saved.Getenv("LANDLINE_URL")
	hub, err := credentialClient(saved, url)
	if err != nil {
		return machineProblem{err}
	}
	host := s.env.Host
	identity, harnessSession := s.registrationClaims()
	out, err := hub.Register(model.RegisterRequest{
		Seed: identity.Seed, Harness: identity.Harness, Host: host, Session: harnessSession,
		Folder: identity.Folder, Branch: identity.Branch, Worktree: identity.Worktree, HarnessVersion: identity.HarnessVersion, LandlineVersion: identity.LandlineVersion,
		LandlineCommit: identity.LandlineCommit, LandlineDate: identity.LandlineDate,
		Model: identity.Model, Effort: identity.Effort, Project: identity.Project,
	})
	if err != nil {
		return hubDown(err, url)
	}
	replaced := s.id
	s.identity, s.id, s.client = identity, out.ID, client.New(url, out.Token)
	raw, _ := json.Marshal(session{URL: url, Token: out.Token})
	if os.MkdirAll(s.env.ConfigDir, 0o700) == nil {
		path := filepath.Join(s.env.ConfigDir, "session-"+out.ID+".json")
		if os.WriteFile(path, raw, 0o600) == nil {
			os.Chmod(path, 0o600)
		}
	}
	if replaced != "" && replaced != out.ID {
		os.Remove(filepath.Join(s.env.ConfigDir, "session-"+replaced+".json"))
	}
	return nil
}

func (s *Session) registrationClaims() (Identity, string) {
	if s.pinned != nil {
		pinned := Identity{Harness: s.pinned.harness, HarnessVersion: s.clientVersion}
		return s.detect().With(pinned).With(s.overrides), s.pinned.session
	}
	if s.bridge == nil {
		client := Identity{Harness: HarnessFromClient(s.clientName, s.env.Getenv("AI_AGENT")), HarnessVersion: s.clientVersion}
		return s.detect().With(client).With(s.overrides), s.env.Getenv("CLAUDE_CODE_SESSION_ID")
	}
	claimed := Identity{Harness: s.bridge.Harness, HarnessVersion: s.bridge.HarnessVersion}
	return s.detectFolder(s.bridge.Folder).With(claimed).With(s.overrides), s.bridge.Session
}

func (s *Session) detectFolder(folder string) Identity {
	switch {
	case folder == "":
		return s.detect()
	case s.detectIn != nil:
		return s.detectIn(folder)
	}
	base := filepath.Base(folder)
	return Identity{Seed: base, Folder: base}
}

func (s *Session) current() (*client.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil {
		if err := s.register(); err != nil {
			return nil, err
		}
	}
	return s.client, nil
}

func (s *Session) renewed(stale *client.Client) (*client.Client, error) {
	s.mu.Lock()
	if s.client != stale {
		fresh := s.client
		s.mu.Unlock()
		return fresh, nil
	}
	err := s.register()
	fresh, id, tell := s.client, s.id, s.registeredAgain
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if tell != nil {
		tell(id)
	}
	return fresh, nil
}

func (s *Session) call(do func(*client.Client) error) error {
	return cleanedError(s.callAsAnswered(do))
}

func (s *Session) callAsAnswered(do func(*client.Client) error) error {
	current, err := s.current()
	if err != nil {
		return err
	}
	err = do(current)
	var status *client.StatusError
	if errors.As(err, &status) && status.Status == 401 {
		fresh, registerErr := s.renewed(current)
		if registerErr != nil {
			return registerErr
		}
		current = fresh
		err = do(current)
	}
	return hubDown(err, current.URL)
}

func (s *Session) Send(body model.SendBody) (out model.SendResponse, err error) {
	err = asSessionError(s.call(func(c *client.Client) (e error) { out, e = c.Send(body); return }))
	return
}

func (s *Session) Deliveries(ctx context.Context, handle func(model.Delivery)) error {
	return s.call(func(c *client.Client) error { return c.Stream(ctx, handle) })
}

func (s *Session) Report(id string, report model.DeliveryReport) error {
	return s.call(func(c *client.Client) error { return c.Report(id, report) })
}

func (s *Session) Agents() (out []model.AgentInfo, err error) {
	err = asSessionError(s.call(func(c *client.Client) (e error) { out, e = c.Agents(); return }))
	return
}

func (s *Session) Attach(req model.AttachRequest) (out model.AttachResponse, err error) {
	err = s.call(func(c *client.Client) (e error) { out, e = c.Attach(req); return })
	if err == nil {
		s.mu.Lock()
		s.overrides = s.overrides.With(Identity{Model: req.Model, Effort: req.Effort, Project: req.Project})
		s.mu.Unlock()
	}
	return
}

func (s *Session) Project() (project string, given bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.overrides.Project != "" {
		return s.overrides.Project, true
	}
	return s.identity.Project, false
}

func (s *Session) Status(req model.StatusRequest) (out model.StatusResponse, err error) {
	err = asSessionError(s.call(func(c *client.Client) (e error) { out, e = c.Status(req); return }))
	return
}

func (s *Session) Hello(claims model.BridgeClaims) (model.BridgeHello, error) {
	s.takeBridgeClaims(claims)
	attached, err := s.Attach(model.AttachRequest{Model: claims.Model, Effort: claims.Effort, Project: claims.Project})
	if err != nil {
		return model.BridgeHello{}, asSessionError(err)
	}
	project, _ := s.Project()
	return model.BridgeHello{ID: attached.ID, Project: project, ProjectPeers: attached.ProjectPeers}, nil
}

func (s *Session) takeBridgeClaims(claims model.BridgeClaims) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bridge = &claims
	s.overrides = s.overrides.With(Identity{Model: claims.Model, Effort: claims.Effort, Project: claims.Project})
}

func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != "" {
		os.Remove(filepath.Join(s.env.ConfigDir, "session-"+s.id+".json"))
	}
}
