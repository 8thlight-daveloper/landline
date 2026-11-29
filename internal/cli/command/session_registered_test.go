package command

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/8thlight-daveloper/landline/internal/model"
)

func expiringHub(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	registrations := 0
	rejected := false
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/register", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		registrations++
		n := registrations
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(model.RegisterResponse{ID: "r" + string(rune('0'+n)), Token: "tok"})
	})
	mux.HandleFunc("/v1/agents", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reject := !rejected && registrations == 1
		rejected = rejected || reject
		mu.Unlock()
		if reject {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(model.ErrorResponse{Error: "missing or unknown agent token"})
			return
		}
		_ = json.NewEncoder(w).Encode([]model.AgentInfo{})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestRegisteringAgainAfterAnExpiredTokenTellsTheCallbackTheNewID(t *testing.T) {
	t.Parallel()
	s := bridgeSession(t, expiringHub(t).URL)
	var told []string
	s.SetRegisteredAgain(func(id string) { told = append(told, id) })
	if _, err := s.Agents(); err != nil {
		t.Fatal(err)
	}
	if len(told) != 1 || told[0] != "r2" {
		t.Fatalf("told %v, want [r2]", told)
	}
}

func TestTheFirstRegistrationDoesNotTellTheCallback(t *testing.T) {
	t.Parallel()
	hub := &bridgeHub{}
	srv := httptest.NewServer(hub.handler())
	defer srv.Close()
	s := bridgeSession(t, srv.URL)
	s.SetRegisteredAgain(func(id string) { t.Fatalf("told %s on the first registration", id) })
	_, _ = s.Agents()
}
