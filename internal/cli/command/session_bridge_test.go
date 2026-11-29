package command

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	bridge "github.com/8thlight-daveloper/landline/contracts/bridge/server"
	"github.com/8thlight-daveloper/landline/internal/model"
)

var _ bridge.Session = (*Session)(nil)

type bridgeHub struct {
	mu         sync.Mutex
	registered []model.RegisterRequest
	attached   []model.AttachRequest
	attachFail int
	answer     int
}

func (h *bridgeHub) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/register", func(w http.ResponseWriter, r *http.Request) {
		var body model.RegisterRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		h.mu.Lock()
		h.registered = append(h.registered, body)
		n := len(h.registered)
		h.mu.Unlock()
		_ = json.NewEncoder(w).Encode(model.RegisterResponse{ID: "a" + string(rune('0'+n)), Token: "tok"})
	})
	mux.HandleFunc("/v1/attach", func(w http.ResponseWriter, r *http.Request) {
		var body model.AttachRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		h.mu.Lock()
		h.attached = append(h.attached, body)
		fail := h.attachFail > 0
		if fail {
			h.attachFail--
		}
		h.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(model.ErrorResponse{Error: "the switchboard is busy"})
			return
		}
		_ = json.NewEncoder(w).Encode(model.AttachResponse{ID: "a1", ProjectPeers: 2})
	})
	refuse := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(model.ErrorResponse{Error: "not connected"})
	}
	mux.HandleFunc("/v1/send", refuse)
	mux.HandleFunc("/v1/agents", refuse)
	mux.HandleFunc("/v1/status", refuse)
	return mux
}

func (h *bridgeHub) registrations() []model.RegisterRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]model.RegisterRequest(nil), h.registered...)
}

func bridgeSession(t *testing.T, url string) *Session {
	t.Helper()
	env := Env{ConfigDir: t.TempDir(), Host: "mac", Getenv: func(k string) string {
		return map[string]string{
			"LANDLINE_URL": url, "LANDLINE_SECRET": "0123456789abcdef", "CLAUDE_CODE_SESSION_ID": "from-the-environment",
			"AI_AGENT": "claude-code_2-1-296_harness",
		}[k]
	}}
	s := NewSession(env, func() Identity { return Identity{Seed: "process", Folder: "process", Project: "process-project"} }, Identity{LandlineVersion: "0.2.0"})
	s.SetFolderDetector(func(dir string) Identity {
		return Identity{Seed: "app", Folder: "app", Branch: "main", Worktree: "app-wt", Project: "derived", Effort: "env-effort"}
	})
	return s
}

func failureOf(t *testing.T, err error) model.SessionFailure {
	t.Helper()
	var failed *model.SessionError
	if !errors.As(err, &failed) {
		t.Fatalf("want a *model.SessionError, got %T: %v", err, err)
	}
	return failed.Failure
}

func TestHelloRegistersWithTheClaimsAndAnswersIDProjectAndPeers(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	answer, err := s.Hello(model.BridgeClaims{
		Harness: "pi", Session: "s-7f3a", Folder: "/home/alpha/app", HarnessVersion: "1.5.2",
		Model: "example-model", Effort: "high", Project: "chosen",
	})
	if err != nil {
		t.Fatal(err)
	}
	if answer != (model.BridgeHello{ID: "a1", Project: "chosen", ProjectPeers: 2}) {
		t.Fatalf("answer %+v", answer)
	}
	got := hub.registrations()
	if len(got) != 1 {
		t.Fatalf("registrations %+v", got)
	}
	want := model.RegisterRequest{
		Seed: "app", Harness: "pi", Host: "mac", Session: "s-7f3a", Folder: "app", Branch: "main", Worktree: "app-wt",
		HarnessVersion: "1.5.2", LandlineVersion: "0.2.0", Model: "example-model", Effort: "high", Project: "chosen",
	}
	if got[0] != want {
		t.Fatalf("registered %+v, want %+v", got[0], want)
	}
}

func TestHelloWithoutAProjectAnswersTheDerivedOne(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	answer, err := s.Hello(model.BridgeClaims{Harness: "pi", Session: "s-1", Folder: "/home/alpha/app"})
	if err != nil {
		t.Fatal(err)
	}
	if answer.Project != "derived" {
		t.Fatalf("answer %+v", answer)
	}
	if got := hub.registrations()[0]; got.Project != "derived" || got.Session != "s-1" || got.Harness != "pi" {
		t.Fatalf("registered %+v", got)
	}
}

func TestHelloWithoutAFolderDetectsTheProcessFolder(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	if _, err := s.Hello(model.BridgeClaims{Harness: "pi", Session: "s-1"}); err != nil {
		t.Fatal(err)
	}
	if got := hub.registrations()[0]; got.Seed != "process" || got.Session != "s-1" || got.Harness != "pi" {
		t.Fatalf("registered %+v", got)
	}
}

func TestARetriedHelloKeepsTheRegistrationAndSendsTheNewClaimsWithAttach(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{attachFail: 1}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	claims := model.BridgeClaims{Harness: "pi", Session: "s-1", Folder: "/home/alpha/app", Model: "m1"}
	if _, err := s.Hello(claims); err == nil {
		t.Fatal("the first hello should fail")
	}
	claims.Model, claims.Effort = "m2", "low"
	answer, err := s.Hello(claims)
	if err != nil {
		t.Fatal(err)
	}
	if len(hub.registrations()) != 1 || answer.ID != "a1" {
		t.Fatalf("registrations %+v, answer %+v", hub.registrations(), answer)
	}
	if got := hub.attached[len(hub.attached)-1]; got != (model.AttachRequest{Model: "m2", Effort: "low"}) {
		t.Fatalf("the retry attached %+v", got)
	}
}

func TestAnExpiredTokenDuringHelloRegistersAgainWithTheHelloClaims(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var registered []model.RegisterRequest
	rejected := true
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/register", func(w http.ResponseWriter, r *http.Request) {
		var body model.RegisterRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		registered = append(registered, body)
		n := len(registered)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(model.RegisterResponse{ID: "b" + string(rune('0'+n)), Token: "tok"})
	})
	mux.HandleFunc("/v1/attach", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reject := rejected
		rejected = false
		mu.Unlock()
		if reject {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(model.ErrorResponse{Error: "missing or unknown agent token"})
			return
		}
		_ = json.NewEncoder(w).Encode(model.AttachResponse{ID: "b2"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	answer, err := s.Hello(model.BridgeClaims{Harness: "pi", Session: "s-9", Folder: "/home/alpha/app", Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if answer.ID != "b2" || len(registered) != 2 {
		t.Fatalf("answer %+v, registrations %+v", answer, registered)
	}
	if registered[1].Session != "s-9" || registered[1].Harness != "pi" || registered[1].Model != "m1" {
		t.Fatalf("the second registration %+v", registered[1])
	}
}

func TestEachBridgeCallFailsWithASessionErrorThatSaysWhatWentWrong(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	if _, err := s.Hello(model.BridgeClaims{Harness: "pi", Session: "s-1"}); err != nil {
		t.Fatal(err)
	}
	_, sendErr := s.Send(model.SendBody{To: "b7c1", Body: "hi"})
	_, agentsErr := s.Agents()
	_, statusErr := s.Status(model.StatusRequest{Task: "ship"})
	for name, err := range map[string]error{"send": sendErr, "agents": agentsErr, "status": statusErr} {
		if failureOf(t, err) != model.SessionRefused {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !strings.Contains(sendErr.Error(), "not connected") {
		t.Fatalf("the refusal lost the switchboard's text: %q", sendErr.Error())
	}
}

func TestAnUnreachableSwitchboardIsASessionUnreachableFailure(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	s := bridgeSession(t, url)
	_, helloErr := s.Hello(model.BridgeClaims{Harness: "pi", Session: "s-1"})
	_, sendErr := s.Send(model.SendBody{To: "b7c1", Body: "hi"})
	_, agentsErr := s.Agents()
	_, statusErr := s.Status(model.StatusRequest{Task: "ship"})
	for name, err := range map[string]error{"hello": helloErr, "send": sendErr, "agents": agentsErr, "status": statusErr} {
		if failureOf(t, err) != model.SessionUnreachable {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAProblemOnThisMachineIsASessionMachineProblemFailure(t *testing.T) {
	t.Parallel()
	env := Env{ConfigDir: t.TempDir(), Host: "mac", Getenv: func(string) string { return "" }}
	s := NewSession(env, func() Identity { return Identity{Seed: "x", Folder: "x"} }, Identity{})
	_, helloErr := s.Hello(model.BridgeClaims{Harness: "pi", Session: "s-1"})
	_, sendErr := s.Send(model.SendBody{To: "b7c1", Body: "hi"})
	for name, err := range map[string]error{"hello": helloErr, "send": sendErr} {
		if failureOf(t, err) != model.SessionMachineProblem {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARefusalIsKnownByItsStatusAndNotByItsText(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/register", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(model.RegisterResponse{ID: "a1", Token: "tok"})
	})
	mux.HandleFunc("/v1/send", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(model.ErrorResponse{Error: "dial tcp: connection refused; no such host"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	_, err := s.Send(model.SendBody{To: "b7c1", Body: "hi"})
	if failureOf(t, err) != model.SessionRefused {
		t.Fatalf("a refusal whose text mentions the network was %v", err)
	}
}
