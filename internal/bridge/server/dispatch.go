package server

import "encoding/json"

const (
	methodDescribe   = "landline/describe"
	methodHello      = "landline/hello"
	methodSend       = "landline/send"
	methodAgents     = "landline/agents"
	methodStatus     = "landline/status"
	methodReport     = "landline/report"
	methodDelivery   = "landline/delivery"
	methodRegistered = "landline/registered"
	methodPing       = "ping"

	identityFlagMessage = "--as and LANDLINE_AS do not apply to the bridge"
	notReachedMessage   = "this session has not reached the Landline switchboard yet"
)

var bridgeMethods = map[string]bool{
	methodDescribe: true, methodHello: true, methodSend: true,
	methodAgents: true, methodStatus: true, methodReport: true,
}

func (s *Server) dispatch(req request) {
	switch {
	case req.method == methodPing:
		s.reply(req.id, struct{}{})
	case !bridgeMethods[req.method]:
		s.fail(req.id, codeMethodNotFound, "method not found: "+req.method)
	case s.identityFlagSet:
		s.fail(req.id, codeInvalidRequest, identityFlagMessage)
	default:
		s.route(req)
	}
}

func (s *Server) route(req request) {
	switch req.method {
	case methodDescribe:
		s.reply(req.id, describeResult())
	case methodHello:
		s.hello(req)
	default:
		s.routeAfterHello(req)
	}
}

func (s *Server) routeAfterHello(req request) {
	if !s.isHelloDone() {
		s.fail(req.id, codeNotReachedYet, notReachedMessage)
		return
	}
	switch req.method {
	case methodSend:
		s.send(req)
	case methodAgents:
		s.agents(req)
	case methodStatus:
		s.status(req)
	case methodReport:
		s.report(req)
	}
}

func (s *Server) isHelloDone() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.helloDone
}

func (s *Server) answerApart(id json.RawMessage, call func() (any, error)) {
	go func() {
		result, err := call()
		if err != nil {
			code, message := sessionFault(err)
			s.fail(id, code, message)
			return
		}
		s.reply(id, result)
	}()
}
