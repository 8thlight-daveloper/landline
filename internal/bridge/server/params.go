package server

import (
	"bytes"
	"encoding/json"
	"math"
)

type kind int

const (
	text kind = iota
	flag
	whole
)

type field struct {
	name     string
	kind     kind
	required bool
}

type params map[string]json.RawMessage

func invalidParams(message string) *rpcError {
	return &rpcError{codeInvalidParams, message}
}

func readParams(raw json.RawMessage, fields []field) (params, *rpcError) {
	object, ok := asObject(raw)
	if !ok {
		return nil, invalidParams("params must be an object")
	}
	for name, value := range object {
		declared, known := lookup(fields, name)
		if !known {
			return nil, invalidParams("unknown param: " + name)
		}
		if !hasKind(value, declared.kind) {
			return nil, invalidParams("param " + name + " has the wrong type")
		}
	}
	for _, declared := range fields {
		if _, given := object[declared.name]; declared.required && !given {
			return nil, invalidParams("missing param: " + declared.name)
		}
	}
	return object, nil
}

func asObject(raw json.RawMessage) (params, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == nullID {
		return params{}, true
	}
	var object params
	if json.Unmarshal(trimmed, &object) != nil || object == nil {
		return nil, false
	}
	return object, true
}

func lookup(fields []field, name string) (field, bool) {
	for _, each := range fields {
		if each.name == name {
			return each, true
		}
	}
	return field{}, false
}

func hasKind(raw json.RawMessage, want kind) bool {
	if string(bytes.TrimSpace(raw)) == nullID {
		return false
	}
	switch want {
	case text:
		var value string
		return json.Unmarshal(raw, &value) == nil
	case flag:
		var value bool
		return json.Unmarshal(raw, &value) == nil
	}
	_, ok := wholeNumber(raw)
	return ok
}

func wholeNumber(raw json.RawMessage) (int64, bool) {
	var value float64
	if json.Unmarshal(raw, &value) != nil || value != math.Trunc(value) || math.Abs(value) > 1<<53 {
		return 0, false
	}
	return int64(value), true
}

func (p params) text(name string) string {
	var value string
	_ = json.Unmarshal(p[name], &value)
	return value
}

func (p params) flag(name string) bool {
	var value bool
	_ = json.Unmarshal(p[name], &value)
	return value
}

func (p params) has(name string) bool {
	_, given := p[name]
	return given
}
