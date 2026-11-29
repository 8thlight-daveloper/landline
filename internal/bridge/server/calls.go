package server

import (
	"errors"

	"github.com/8thlight-daveloper/landline/internal/model"
)

var (
	sendFields = []field{
		{"to", text, true}, {"body", text, true},
		{"thread", text, false}, {"kind", text, false}, {"in_reply_to", text, false},
	}
	statusFields = []field{{"task", text, true}}
)

func sessionFault(err error) (int, string) {
	var failed *model.SessionError
	if !errors.As(err, &failed) {
		return codeRefused, err.Error()
	}
	switch failed.Failure {
	case model.SessionUnreachable:
		return codeUnreachable, failed.Text
	case model.SessionMachineProblem:
		return codeMachineProblem, failed.Text
	}
	return codeRefused, failed.Text
}

func (s *Server) send(req request) {
	given, problem := readParams(req.params, sendFields)
	if problem != nil {
		s.failWith(req.id, problem)
		return
	}
	body := model.SendBody{
		To: given.text("to"), Body: given.text("body"), Thread: given.text("thread"),
		Kind: model.Kind(given.text("kind")), InReplyTo: given.text("in_reply_to"),
	}
	s.answerApart(req.id, func() (any, error) { return s.session.Send(body) })
}

func (s *Server) agents(req request) {
	if _, problem := readParams(req.params, nil); problem != nil {
		s.failWith(req.id, problem)
		return
	}
	s.answerApart(req.id, func() (any, error) {
		agents, err := s.session.Agents()
		if agents == nil {
			agents = []model.AgentInfo{}
		}
		return map[string]any{"agents": agents}, err
	})
}

func (s *Server) status(req request) {
	given, problem := readParams(req.params, statusFields)
	if problem != nil {
		s.failWith(req.id, problem)
		return
	}
	asked := model.StatusRequest{Task: given.text("task")}
	s.answerApart(req.id, func() (any, error) { return s.session.Status(asked) })
}
