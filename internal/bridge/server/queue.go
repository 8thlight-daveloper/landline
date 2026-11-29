package server

import (
	"errors"
	"strings"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const (
	reasonNoText       = "the delivery has no text"
	reasonChallenge    = "this session cannot run a Codex wake"
	reasonNoMessage    = "the message delivery has no message"
	reasonNoMarker     = "the delivery text lacks the landline marker"
	reasonBusy         = "the session was busy with an earlier delivery"
	reasonMayArrive    = "the plugin did not report the delivery, and it may still arrive"
	reasonStreamEnded  = "the stream ended before delivery"
	reasonSessionEnded = "the session ended"
	markerPrefix       = "[landline] " + model.Marker + "\n"
)

type phase int

const (
	holding phase = iota
	awaiting
	late
)

type queued struct {
	id       string
	text     string
	meta     map[string]string
	deadline time.Time
	report   func(model.DeliveryReport) error
	phase    phase
}

type settlement struct {
	entry  *queued
	reason string
}

type plan struct {
	settle []settlement
	send   *queued
}

func (s *Server) Deliver(delivery model.Delivery, readAt time.Time, report func(model.DeliveryReport) error) {
	entry := &queued{id: delivery.ID, report: report, deadline: readAt.Add(s.limit)}
	if reason := refusal(delivery); reason != "" {
		s.settle(settlement{entry, reason})
		return
	}
	entry.text, entry.meta = delivery.Text, metaOf(delivery.Message)
	s.mu.Lock()
	if s.exited {
		s.mu.Unlock()
		s.settle(settlement{entry, reasonSessionEnded})
		return
	}
	s.held = append(s.held, entry)
	expiry := s.clock.Until(entry.deadline)
	next := s.advance()
	s.mu.Unlock()
	go s.expireWhenDue(entry, expiry)
	s.carryOut(next)
}

func refusal(delivery model.Delivery) string {
	switch {
	case delivery.Text == "":
		return reasonNoText
	case delivery.Kind == model.DeliveryChallenge:
		return reasonChallenge
	case delivery.Kind != model.DeliveryMessage:
		return "unknown delivery kind: " + string(delivery.Kind)
	case delivery.Message == nil:
		return reasonNoMessage
	case !strings.HasPrefix(delivery.Text, markerPrefix):
		return reasonNoMarker
	}
	return ""
}

func metaOf(message *model.WireEnvelope) map[string]string {
	meta := map[string]string{
		"from": message.From, "thread": message.Thread, "kind": string(message.Kind), "id": message.ID,
	}
	if message.InReplyTo != "" {
		meta["in_reply_to"] = message.InReplyTo
	}
	return meta
}

func (s *Server) advance() plan {
	var next plan
	for s.ready && s.current == nil && len(s.held) > 0 {
		head := s.held[0]
		s.held = s.held[1:]
		if !s.clock.Now().Before(head.deadline) {
			next.settle = append(next.settle, settlement{head, reasonBusy})
			continue
		}
		head.phase = awaiting
		s.current = head
		next.send = head
		s.watch(head)
	}
	return next
}

func (s *Server) carryOut(next plan) {
	s.settle(next.settle...)
	if next.send == nil {
		return
	}
	s.write(notification{JSONRPC: version, Method: methodDelivery, Params: map[string]any{
		"id": next.send.id, "text": next.send.text, "meta": next.send.meta,
	}})
}

func (s *Server) settle(items ...settlement) {
	for _, item := range items {
		err := item.entry.report(model.DeliveryReport{Error: item.reason})
		if err == nil {
			continue
		}
		if item.reason == reasonStreamEnded && errors.Is(err, model.ErrDeliveryGone) {
			continue
		}
		s.noticeRefusedReport(item.entry.id, err)
	}
}

func (s *Server) watch(entry *queued) {
	atDeadline := s.clock.Until(entry.deadline)
	atGiveUp := s.clock.Until(entry.deadline.Add(s.limit))
	go func() {
		if !s.waitFor(atDeadline) {
			return
		}
		s.passDeadline(entry)
		if !s.waitFor(atGiveUp) {
			return
		}
		s.giveUp(entry)
	}()
}

func (s *Server) waitFor(timer <-chan time.Time) bool {
	select {
	case <-timer:
		return true
	case <-s.done:
		return false
	}
}

func (s *Server) expireWhenDue(entry *queued, timer <-chan time.Time) {
	if !s.waitFor(timer) {
		return
	}
	s.mu.Lock()
	removed := s.removeHeld(entry)
	s.mu.Unlock()
	if removed {
		s.settle(settlement{entry, reasonBusy})
	}
}

func (s *Server) removeHeld(entry *queued) bool {
	for i, each := range s.held {
		if each == entry {
			s.held = append(s.held[:i], s.held[i+1:]...)
			return true
		}
	}
	return false
}

func (s *Server) passDeadline(entry *queued) {
	s.mu.Lock()
	owed := s.current == entry && entry.phase == awaiting
	if owed {
		entry.phase = late
	}
	s.mu.Unlock()
	if owed {
		s.settle(settlement{entry, reasonMayArrive})
	}
}

func (s *Server) giveUp(entry *queued) {
	s.mu.Lock()
	if s.current != entry {
		s.mu.Unlock()
		return
	}
	s.current = nil
	next := s.advance()
	s.mu.Unlock()
	s.noticeGaveUp(entry.id, 2*s.limit)
	s.carryOut(next)
}

func (s *Server) StreamEnded() {
	s.mu.Lock()
	dropped := s.held
	s.held = nil
	s.mu.Unlock()
	for _, entry := range dropped {
		s.settle(settlement{entry, reasonStreamEnded})
	}
}

func (s *Server) finish() {
	s.mu.Lock()
	s.exited = true
	var owed []settlement
	for _, entry := range s.held {
		owed = append(owed, settlement{entry, reasonSessionEnded})
	}
	if s.current != nil && s.current.phase == awaiting {
		owed = append(owed, settlement{s.current, reasonSessionEnded})
	}
	s.held, s.current = nil, nil
	s.mu.Unlock()
	s.closeDone.Do(func() { close(s.done) })
	s.settle(owed...)
}
