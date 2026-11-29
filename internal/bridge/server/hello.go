package server

import (
	"os"
	"path/filepath"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const (
	supportedBridge     = 1
	unknownBridgeText   = "this process speaks bridge version 1 only. Run landline setup to update the plugin"
	folderMessage       = "folder must be an absolute path to a folder that exists"
	retryChangedMessage = "a retried hello may change only model, effort, and project"
	repeatedHelloText   = "landline/hello already succeeded for this session"
)

var helloFields = []field{
	{"bridge", whole, true}, {"harness", text, true}, {"session", text, true},
	{"folder", text, false}, {"harness_version", text, false},
	{"model", text, false}, {"effort", text, false}, {"project", text, false},
}

func (s *Server) hello(req request) {
	if s.isHelloDone() {
		s.fail(req.id, codeInvalidRequest, repeatedHelloText)
		return
	}
	claims, problem := s.helloClaims(req)
	if problem != nil {
		s.failWith(req.id, problem)
		return
	}
	hello, err := s.session.Hello(claims)
	s.rememberHello(claims)
	if err != nil {
		code, message := sessionFault(err)
		s.fail(req.id, code, message)
		return
	}
	s.reply(req.id, map[string]any{"id": hello.ID, "project": hello.Project, "project_peers": hello.ProjectPeers})
	s.openDeliveries()
}

func (s *Server) helloClaims(req request) (model.BridgeClaims, *rpcError) {
	object, ok := asObject(req.params)
	bridge, given := object["bridge"]
	if !ok || !given || !hasKind(bridge, whole) {
		return model.BridgeClaims{}, invalidParams("param bridge must be an integer")
	}
	if number, _ := wholeNumber(bridge); number != supportedBridge {
		return model.BridgeClaims{}, &rpcError{codeUnknownVersion, unknownBridgeText}
	}
	fields, problem := readParams(req.params, helloFields)
	if problem != nil {
		return model.BridgeClaims{}, problem
	}
	claims := model.BridgeClaims{
		Harness: fields.text("harness"), Session: fields.text("session"), Folder: fields.text("folder"),
		HarnessVersion: fields.text("harness_version"), Model: fields.text("model"),
		Effort: fields.text("effort"), Project: fields.text("project"),
	}
	if claims.Harness == "" || claims.Session == "" {
		return model.BridgeClaims{}, invalidParams("harness and session are required")
	}
	if claims.Folder != "" && !existingFolder(claims.Folder) {
		return model.BridgeClaims{}, invalidParams(folderMessage)
	}
	if s.changesFixedClaims(claims) {
		return model.BridgeClaims{}, invalidParams(retryChangedMessage)
	}
	return claims, nil
}

func existingFolder(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (s *Server) changesFixedClaims(claims model.BridgeClaims) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := s.lastHello
	return last != nil && (last.Harness != claims.Harness || last.Session != claims.Session ||
		last.Folder != claims.Folder || last.HarnessVersion != claims.HarnessVersion)
}

func (s *Server) rememberHello(claims model.BridgeClaims) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastHello = &claims
}

func (s *Server) openDeliveries() {
	s.mu.Lock()
	s.helloDone = true
	s.ready = true
	next := s.advance()
	s.mu.Unlock()
	s.carryOut(next)
}
