package server

import (
	"bytes"
	"encoding/json"
)

const version = "2.0"

const (
	codeParse           = -32700
	codeInvalidRequest  = -32600
	codeMethodNotFound  = -32601
	codeInvalidParams   = -32602
	codeNotReachedYet   = -32002
	codeRefused         = -32003
	codeUnreachable     = -32004
	codeUnknownVersion  = -32005
	codeNotWaiting      = -32006
	codeMachineProblem  = -32007
	nullID              = "null"
	batchRefusedMessage = "batch requests are not supported"
)

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type request struct {
	id     json.RawMessage
	method string
	params json.RawMessage
}

type fault struct {
	id    json.RawMessage
	error rpcError
}

func parseLine(line []byte) (req request, notice bool, bad *fault) {
	trimmed := bytes.TrimSpace(line)
	if !json.Valid(trimmed) {
		return request{}, false, &fault{json.RawMessage(nullID), rpcError{codeParse, "parse error"}}
	}
	if trimmed[0] == '[' {
		return request{}, false, &fault{json.RawMessage(nullID), rpcError{codeInvalidRequest, batchRefusedMessage}}
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(trimmed, &fields) != nil {
		return request{}, false, &fault{json.RawMessage(nullID), rpcError{codeInvalidRequest, "invalid request"}}
	}
	id, hasID := fields["id"]
	if !hasID {
		return request{}, true, nil
	}
	if !isStringOrNumber(id) {
		return request{}, false, &fault{json.RawMessage(nullID), rpcError{codeInvalidRequest, "invalid request id"}}
	}
	var method string
	if json.Unmarshal(fields["method"], &method) != nil || method == "" {
		return request{}, false, &fault{id, rpcError{codeInvalidRequest, "invalid request: no method"}}
	}
	return request{id: id, method: method, params: fields["params"]}, false, nil
}

func isStringOrNumber(raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	switch value.(type) {
	case string, float64:
		return true
	}
	return false
}

func (s *Server) handleLine(line []byte) {
	req, notice, bad := parseLine(line)
	switch {
	case bad != nil:
		s.fail(bad.id, bad.error.Code, bad.error.Message)
	case notice:
	default:
		s.dispatch(req)
	}
}

func (s *Server) reply(id json.RawMessage, result any) {
	s.write(response{JSONRPC: version, ID: id, Result: result})
}

func (s *Server) fail(id json.RawMessage, code int, message string) {
	s.write(response{JSONRPC: version, ID: id, Error: &rpcError{code, message}})
}

func (s *Server) failWith(id json.RawMessage, problem *rpcError) {
	s.fail(id, problem.Code, problem.Message)
}

func (s *Server) write(line any) {
	encoded, err := json.Marshal(line)
	if err != nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.out == nil {
		return
	}
	_, _ = s.out.Write(append(encoded, '\n'))
}
