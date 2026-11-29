package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	bridge "github.com/8thlight-daveloper/landline/internal/bridge/server"
	"github.com/8thlight-daveloper/landline/internal/cli/command"
	"github.com/8thlight-daveloper/landline/internal/delivery/runner"
	"github.com/8thlight-daveloper/landline/internal/model"
	"github.com/8thlight-daveloper/landline/internal/protocol/selector"
)

const deliveryLimitVariable = "LANDLINE_BRIDGE_DELIVERY_LIMIT"

var variablesTheBridgeIgnores = []string{
	"LANDLINE_PROJECT", "LANDLINE_MODEL", "LANDLINE_FOLDER", "LANDLINE_EFFORT",
	"CLAUDE_EFFORT", "CLAUDE_CODE_SESSION_ID", "AI_AGENT",
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

func (wallClock) Until(deadline time.Time) <-chan time.Time { return time.After(time.Until(deadline)) }

type streamStartingSession struct {
	*command.Session
	start     func()
	startOnce sync.Once
	greeted   atomic.Bool
}

func (s *streamStartingSession) Hello(claims model.BridgeClaims) (model.BridgeHello, error) {
	answer, err := s.Session.Hello(claims)
	if err == nil {
		s.greeted.Store(true)
		s.startOnce.Do(s.start)
	}
	return answer, err
}

func (p process) ignoredVariables() []string {
	var set []string
	for _, variable := range variablesTheBridgeIgnores {
		if p.getenv(variable) != "" {
			set = append(set, variable)
		}
	}
	return set
}

func deliveryLimit(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	limit, err := time.ParseDuration(raw)
	if err != nil || limit < 0 {
		return 0, fmt.Errorf("%s must be a Go duration that is not negative, such as 2s, and it is %q", deliveryLimitVariable, raw)
	}
	return limit, nil
}

func (p process) sessionWithoutIgnoredSettings() (*command.Session, command.Env) {
	env := p.env()
	ignored := map[string]bool{}
	for _, variable := range variablesTheBridgeIgnores {
		ignored[variable] = true
	}
	env.Getenv = func(key string) string {
		if ignored[key] {
			return ""
		}
		return p.getenv(key)
	}
	dir, _ := os.Getwd()
	session := command.NewSession(env, func() command.Identity { return command.DetectIdentity(env, dir, gitRunner) },
		command.Identity{LandlineVersion: version, LandlineCommit: commit, LandlineDate: date})
	session.SetFolderDetector(func(folder string) command.Identity { return command.DetectIdentity(env, folder, gitRunner) })
	return session, env
}

func (p process) bridgeFrontEnd(ignored []string, identityFlagSet bool) selector.FrontEnd {
	return func(in io.Reader, out io.Writer) error {
		limit, err := deliveryLimit(p.getenv(deliveryLimitVariable))
		if err != nil {
			return err
		}
		session, _ := p.sessionWithoutIgnoredSettings()
		defer session.Close()
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		gate := &streamStartingSession{Session: session}
		server := bridge.New(gate, wallClock{}, limit, ignored, identityFlagSet)
		deliveries := runner.New(runner.Options{
			Switchboard: session,
			Handle:      server.Deliver,
			Gone:        switchboardForgot,
			Notify:      command.NotifyToStderr,
			StreamEnded: server.StreamEnded,
		})
		gate.start = func() { go deliveries.Run(ctx) }
		session.SetRegisteredAgain(func(id string) {
			if gate.greeted.Load() {
				server.Registered(id)
			}
		})
		return server.Serve(in, out, p.errOut)
	}
}
