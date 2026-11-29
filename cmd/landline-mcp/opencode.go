package main

import (
	"errors"
	"os"
	"sync"

	"github.com/8thlight-daveloper/landline/internal/cli/command"
	mcp "github.com/8thlight-daveloper/landline/internal/mcp/server"
	"github.com/8thlight-daveloper/landline/internal/wake/opencode"
)

type opencodeSettings struct {
	ignored   []string
	asApplied bool
}

type clientVersionSlot struct {
	mu      sync.Mutex
	version string
}

func (c *clientVersionSlot) set(_, version string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version = version
}

func (c *clientVersionSlot) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.version
}

func sessionGone(err error) bool { return errors.Is(err, opencode.ErrSessionNotFound) }

func (p process) agentOpener(clientVersion *clientVersionSlot) func(harness, session string) (mcp.AgentHub, error) {
	ignored := map[string]bool{}
	for _, variable := range variablesTheBridgeIgnores {
		ignored[variable] = true
	}
	env := p.env()
	env.Getenv = func(key string) string {
		if ignored[key] {
			return ""
		}
		return p.getenv(key)
	}
	dir, _ := os.Getwd()
	detect := func() command.Identity { return command.DetectIdentity(env, dir, gitRunner) }
	identity := command.Identity{LandlineVersion: version, LandlineCommit: commit, LandlineDate: date}
	return func(harness, session string) (mcp.AgentHub, error) {
		agent := command.NewHarnessSession(env, detect, identity, harness, session)
		agent.SetClient(harness, clientVersion.get())
		return agent, nil
	}
}
