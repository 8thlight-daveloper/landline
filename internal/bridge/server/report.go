package server

import "github.com/8thlight-daveloper/landline/internal/model"

var reportFields = []field{{"id", text, true}, {"ok", flag, true}, {"error", text, false}}

func (s *Server) report(req request) {
	given, problem := readParams(req.params, reportFields)
	if problem != nil {
		s.failWith(req.id, problem)
		return
	}
	report, problem := pluginReport(given)
	if problem != nil {
		s.failWith(req.id, problem)
		return
	}
	entry, lateOwed, next, found := s.takeCurrent(given.text("id"))
	switch {
	case !found:
		s.fail(req.id, codeNotWaiting, "no delivery is waiting for a report with that id")
	case entry.phase == late || lateOwed:
		s.fail(req.id, codeNotWaiting, "the report came after the delivery's limit")
		if lateOwed {
			s.settle(settlement{entry, reasonMayArrive})
		}
	default:
		s.reply(req.id, struct{}{})
		if err := entry.report(report); err != nil {
			s.noticeRefusedReport(entry.id, err)
		}
	}
	s.carryOut(next)
}

func pluginReport(given params) (model.DeliveryReport, *rpcError) {
	ok, reason := given.flag("ok"), given.text("error")
	if ok && reason != "" {
		return model.DeliveryReport{}, invalidParams("a report with ok true must not carry an error")
	}
	if !ok && reason == "" {
		return model.DeliveryReport{}, invalidParams("a report with ok false needs an error")
	}
	return model.DeliveryReport{OK: ok, Error: reason}, nil
}

func (s *Server) takeCurrent(id string) (entry *queued, lateOwed bool, next plan, found bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry = s.current
	if entry == nil || entry.id != id {
		return nil, false, plan{}, false
	}
	lateOwed = entry.phase == awaiting && !s.clock.Now().Before(entry.deadline)
	if lateOwed {
		entry.phase = late
	}
	s.current = nil
	return entry, lateOwed, s.advance(), true
}
