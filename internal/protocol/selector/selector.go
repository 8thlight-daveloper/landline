package selector

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	bridgePrefix       = "landline/"
	pingMethod         = "ping"
)

type FrontEnd func(in io.Reader, out io.Writer) error

type Options struct {
	MCP    FrontEnd
	Bridge FrontEnd
}

type Selector struct {
	options Options
}

func New(options Options) *Selector {
	return &Selector{options: options}
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
}

type reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *replyError     `json:"error,omitempty"`
}

type replyError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type verdict int

const (
	skip verdict = iota
	answered
	notification
	pickMCP
	pickBridge
)

func (s *Selector) Serve(in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	var notifications [][]byte
	for {
		raw, readErr := reader.ReadBytes('\n')
		line := bytes.TrimSpace(raw)
		if len(line) > 0 {
			answer, outcome := classify(line)
			if answer != nil {
				if err := write(out, answer); err != nil {
					return err
				}
			}
			switch outcome {
			case notification:
				notifications = append(notifications, line)
			case pickMCP:
				return s.options.MCP(chosenInput(notifications, line, reader, readErr), out)
			case pickBridge:
				return s.options.Bridge(chosenInput(nil, line, reader, readErr), out)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func chosenInput(notifications [][]byte, choosing []byte, rest io.Reader, readErr error) io.Reader {
	var head bytes.Buffer
	for _, note := range notifications {
		head.Write(note)
		head.WriteByte('\n')
	}
	head.Write(choosing)
	head.WriteByte('\n')
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return io.MultiReader(&head, failingReader{readErr})
	}
	return io.MultiReader(&head, rest)
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func classify(line []byte) (*reply, verdict) {
	if line[0] == '[' {
		return refusal(nil, codeInvalidRequest, "batch requests are not supported"), answered
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return refusal(nil, codeParseError, "parse error"), answered
	}
	if len(req.ID) == 0 {
		return nil, notification
	}
	if !validID(req.ID) {
		return refusal(nil, codeInvalidRequest, "id must be a string or a number"), answered
	}
	if req.Method == "" {
		return refusal(req.ID, codeInvalidRequest, "method is required"), answered
	}
	if req.Method == pingMethod {
		return &reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage("{}")}, answered
	}
	if strings.HasPrefix(req.Method, bridgePrefix) {
		return nil, pickBridge
	}
	return nil, pickMCP
}

func refusal(id json.RawMessage, code int, message string) *reply {
	if id == nil {
		id = json.RawMessage("null")
	}
	return &reply{JSONRPC: "2.0", ID: id, Error: &replyError{Code: code, Message: message}}
}

func validID(id json.RawMessage) bool {
	var value any
	if err := json.Unmarshal(id, &value); err != nil {
		return false
	}
	switch value.(type) {
	case string, float64:
		return true
	}
	return false
}

func write(out io.Writer, answer *reply) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(answer); err != nil {
		return err
	}
	_, err := out.Write(encoded.Bytes())
	return err
}
