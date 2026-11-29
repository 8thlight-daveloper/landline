package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/8thlight-daveloper/landline/internal/delivery/runner"
	"github.com/8thlight-daveloper/landline/internal/model"
)

const (
	opencodeClient       = "opencode"
	opencodeSessionMeta  = "ai.opencode/sessionID"
	noOpencodeSession    = "this call names no opencode session"
	identityFlagRefused  = "--as and LANDLINE_AS do not apply to opencode"
	codexRefusedPrefix   = "it cannot run a Codex wake"
	codexRegisterRefused = "codex_thread and code do not apply to opencode"
	ignoredNoticePrefix  = "landline-mcp ignores these settings under opencode: "
)

var opencodeSessionID = regexp.MustCompile(`^ses_[A-Za-z0-9]+$`)

type AgentHub interface {
	Hub
	ID() string
	Project() (project string, given bool)
	Close()
}

type heldAgent struct {
	once   sync.Once
	hub    AgentHub
	state  *session
	cancel context.CancelFunc
	err    error
}

type opencodeMode struct {
	options Options
	out     io.Writer
	ctx     context.Context
	active  atomic.Bool
	mu      sync.Mutex
	agents  map[string]*heldAgent
	calls   sync.WaitGroup
}

func newOpencodeMode(ctx context.Context, out io.Writer, options Options) *opencodeMode {
	return &opencodeMode{options: options, out: out, ctx: ctx, agents: map[string]*heldAgent{}}
}

func (m *opencodeMode) notify(text string) {
	if m.options.Notify != nil {
		m.options.Notify(text)
	}
}

func (m *opencodeMode) begin(name string) {
	if name != opencodeClient || m.options.OpenAgent == nil {
		return
	}
	m.active.Store(true)
	if len(m.options.Ignored) > 0 {
		m.notify(ignoredNoticePrefix + strings.Join(m.options.Ignored, ", "))
	}
}

func (m *opencodeMode) serves(method string) bool {
	return m.active.Load() && method == "tools/call"
}

func (m *opencodeMode) answerApart(line []byte) {
	m.calls.Add(1)
	go func() {
		defer m.calls.Done()
		reply := respond(line, m.route)
		if reply == nil {
			return
		}
		if err := write(m.out, reply); err != nil {
			m.notify("landline: writing a reply failed: " + err.Error())
		}
	}()
}

func (m *opencodeMode) route(req request) (any, *rpcError) {
	return m.callTool(req.Params)
}

type opencodeCall struct {
	Name      string                     `json:"name"`
	Arguments map[string]json.RawMessage `json:"arguments"`
	Meta      map[string]json.RawMessage `json:"_meta"`
}

func (m *opencodeMode) callTool(params json.RawMessage) (any, *rpcError) {
	if m.options.AsApplied {
		return textResult(identityFlagRefused, true), nil
	}
	var call opencodeCall
	if len(params) == 0 || json.Unmarshal(params, &call) != nil {
		return nil, invalidParams("tools/call params must be an object with a name")
	}
	id := sessionOf(call.Meta)
	if id == "" {
		return textResult(noOpencodeSession, true), nil
	}
	if call.Name == "landline_register" && namesCodex(call.Arguments) {
		return textResult(codexRegisterRefused, true), nil
	}
	held, err := m.agent(id)
	if err != nil {
		return textResult(err.Error(), true), nil
	}
	return callTool(params, held.hub, held.state)
}

func sessionOf(meta map[string]json.RawMessage) string {
	raw, found := meta[opencodeSessionMeta]
	if !found {
		return ""
	}
	var id string
	if json.Unmarshal(raw, &id) != nil || !opencodeSessionID.MatchString(id) {
		return ""
	}
	return id
}

func namesCodex(arguments map[string]json.RawMessage) bool {
	for _, name := range []string{"codex_thread", "code"} {
		if _, found := present(arguments, name); found {
			return true
		}
	}
	return false
}

func (m *opencodeMode) agent(id string) (*heldAgent, error) {
	m.mu.Lock()
	held := m.agents[id]
	if held == nil {
		held = &heldAgent{}
		m.agents[id] = held
	}
	m.mu.Unlock()
	held.once.Do(func() { m.open(id, held) })
	if held.err != nil {
		m.drop(id, held)
		return nil, held.err
	}
	return held, nil
}

func (m *opencodeMode) open(id string, held *heldAgent) {
	hub, err := m.options.OpenAgent(opencodeClient, id)
	if err != nil {
		held.err = err
		return
	}
	held.hub = hub
	held.state = &session{project: hub.Project, currentID: hub.ID}
	ctx, cancel := context.WithCancel(m.ctx)
	held.cancel = cancel
	deliveries := runner.New(runner.Options{
		Switchboard: hub,
		Handle:      m.handler(id, held),
		Gone:        m.options.Gone,
		Backoff:     m.options.Backoff,
		Sleep:       m.options.Sleep,
		Notify:      m.notify,
	})
	go deliveries.Run(ctx)
}

func (m *opencodeMode) drop(id string, held *heldAgent) {
	m.mu.Lock()
	if m.agents[id] == held {
		delete(m.agents, id)
	}
	m.mu.Unlock()
	if held.cancel != nil {
		held.cancel()
	}
	if held.hub != nil {
		held.hub.Close()
	}
}

func (m *opencodeMode) finish() {
	m.calls.Wait()
	m.mu.Lock()
	held := make([]*heldAgent, 0, len(m.agents))
	ids := make([]string, 0, len(m.agents))
	for id, agent := range m.agents {
		ids = append(ids, id)
		held = append(held, agent)
	}
	m.mu.Unlock()
	for i, agent := range held {
		m.drop(ids[i], agent)
	}
}

func (m *opencodeMode) handler(id string, held *heldAgent) runner.Handler {
	return func(delivery model.Delivery, _ time.Time, report func(model.DeliveryReport) error) {
		result := model.DeliveryReport{OK: true}
		err := m.attempt(id, delivery)
		if err != nil {
			result = model.DeliveryReport{Error: reasonOf(err)}
		}
		if reportErr := report(result); reportErr != nil {
			m.notify("landline: reporting delivery " + delivery.ID + " failed: " + reportErr.Error())
		}
		if err != nil && m.options.SessionGone != nil && m.options.SessionGone(err) {
			m.drop(id, held)
		}
	}
}

func (m *opencodeMode) attempt(id string, delivery model.Delivery) error {
	if delivery.Text == "" {
		return errors.New("the delivery has no text")
	}
	switch delivery.Kind {
	case model.DeliveryChallenge:
		return errors.New(codexRefusedPrefix)
	case model.DeliveryMessage:
		if delivery.Message == nil {
			return errors.New("the message delivery has no message")
		}
		if m.options.OpencodeWaker == nil {
			return errors.New("it has no way to reach its opencode session")
		}
		return m.options.OpencodeWaker.Wake(id, delivery.Text)
	}
	return errors.New("unknown delivery kind: " + string(delivery.Kind))
}
