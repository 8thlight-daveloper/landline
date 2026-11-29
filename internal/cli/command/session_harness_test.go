package command

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/8thlight-daveloper/landline/internal/model"
)

func harnessSession(t *testing.T, url, configDir, harness, harnessSession string) *Session {
	t.Helper()
	env := Env{ConfigDir: configDir, Host: "mac", Getenv: func(k string) string {
		return map[string]string{
			"LANDLINE_URL": url, "LANDLINE_SECRET": "0123456789abcdef", "CLAUDE_CODE_SESSION_ID": "from-the-environment",
			"AI_AGENT": "claude-code_2-1-296_harness",
		}[k]
	}}
	detect := func() Identity {
		return Identity{Seed: "project", Folder: "project", Branch: "main", Project: "derived"}
	}
	return NewHarnessSession(env, detect, Identity{LandlineVersion: "0.2.0"}, harness, harnessSession)
}

func TestAHarnessSessionRegistersWithTheHarnessAndSessionItWasGivenNotTheEnvironments(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := harnessSession(t, srv.URL, t.TempDir(), "opencode", "ses_2a9Fq7")
	if _, err := s.Attach(model.AttachRequest{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	registered := hub.registrations()
	if len(registered) != 1 {
		t.Fatalf("registrations %+v", registered)
	}
	got := registered[0]
	if got.Harness != "opencode" || got.Session != "ses_2a9Fq7" || got.Folder != "project" || got.Project != "derived" {
		t.Fatalf("registered %+v", got)
	}
}

func TestTwoHarnessSessionsRegisterApartAndCloseTheirOwnSessionFiles(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	dir := t.TempDir()
	first := harnessSession(t, srv.URL, dir, "opencode", "ses_one")
	second := harnessSession(t, srv.URL, dir, "opencode", "ses_two")
	for _, s := range []*Session{first, second} {
		if _, err := s.Attach(model.AttachRequest{Model: "m"}); err != nil {
			t.Fatal(err)
		}
	}
	registered := hub.registrations()
	if len(registered) != 2 || registered[0].Session == registered[1].Session {
		t.Fatalf("registrations %+v", registered)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "session-*.json"))
	if len(files) != 2 {
		t.Fatalf("session files %v", files)
	}
	first.Close()
	remaining, _ := filepath.Glob(filepath.Join(dir, "session-*.json"))
	if len(remaining) != 1 {
		t.Fatalf("closing one session must remove only its file, left %v", remaining)
	}
	if _, err := os.Stat(remaining[0]); err != nil {
		t.Fatal(err)
	}
}
