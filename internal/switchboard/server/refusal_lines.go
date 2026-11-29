package server

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	machineregistry "github.com/8thlight-daveloper/landline/internal/machine/registry"
	"github.com/8thlight-daveloper/landline/internal/model"
)

const maxRefusalLinesPerMinute = 10

type refusalReason struct {
	text  string
	group string
}

var (
	unreadableHeaderRefusal = refusalReason{"the signature header cannot be read", "unreadable"}
	unknownNameRefusal      = refusalReason{"no active machine has that name", "unknown"}
	startPeriodRefusal      = refusalReason{"it signed before the switchboard's start period ended", "start"}
	badSignatureRefusal     = refusalReason{"the signature does not match its key", "mismatch"}
	replayedRefusal         = refusalReason{"the signature was already used", "replayed"}
)

func clockReason(skew *model.ClockSkewError) refusalReason {
	if skew.Seconds > 0 {
		return refusalReason{fmt.Sprintf("its clock is %d seconds ahead of the switchboard's", skew.Seconds), "ahead"}
	}
	seconds := skew.Seconds
	if seconds != math.MinInt64 {
		seconds = -seconds
	} else {
		seconds = math.MaxInt64
	}
	return refusalReason{fmt.Sprintf("its clock is %d seconds behind the switchboard's", seconds), "behind"}
}

func reasonFor(err error) (refusalReason, bool) {
	var skew *model.ClockSkewError
	switch {
	case errors.As(err, &skew):
		return clockReason(skew), true
	case errors.Is(err, model.ErrUnknownMachine):
		return unknownNameRefusal, true
	case errors.Is(err, model.ErrBeforeStart):
		return startPeriodRefusal, true
	case errors.Is(err, model.ErrBadSignature):
		return badSignatureRefusal, true
	case errors.Is(err, model.ErrReplayed):
		return replayedRefusal, true
	}
	return refusalReason{}, false
}

func shownMachineName(sent string) string {
	switch {
	case sent == "":
		return "(no name)"
	case machineregistry.ValidMachineName(sent):
		return sent
	}
	return "(not a valid machine name)"
}

type refusalLimiter struct {
	out       io.Writer
	afterFunc func(time.Duration, func())
	mu        sync.Mutex
	minute    time.Time
	pairs     map[string]struct{}
	counted   int
}

func newRefusalLimiter(out io.Writer, afterFunc func(time.Duration, func())) *refusalLimiter {
	if afterFunc == nil {
		afterFunc = func(after time.Duration, run func()) { time.AfterFunc(after, run) }
	}
	return &refusalLimiter{out: out, afterFunc: afterFunc}
}

func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339) }

func (l *refusalLimiter) record(now time.Time, name string, reason refusalReason) {
	if l.out == nil {
		return
	}
	now = now.UTC()
	minute := now.Truncate(time.Minute)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pairs != nil && !l.minute.Equal(minute) {
		l.endMinuteLocked()
	}
	if l.pairs == nil {
		l.minute, l.pairs, l.counted = minute, map[string]struct{}{}, 0
	}
	pair := name + "\x00" + reason.group
	if _, seen := l.pairs[pair]; !seen && len(l.pairs) < maxRefusalLinesPerMinute {
		l.pairs[pair] = struct{}{}
		fmt.Fprintf(l.out, "%s refused a signed request from machine %s: %s\n", stamp(now), name, reason.text)
		return
	}
	l.counted++
	if l.counted == 1 {
		l.afterFunc(minute.Add(time.Minute).Sub(now), func() { l.fire(minute) })
	}
}

func (l *refusalLimiter) fire(minute time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pairs != nil && l.minute.Equal(minute) {
		l.endMinuteLocked()
	}
}

func (l *refusalLimiter) endMinuteLocked() {
	if l.counted > 0 {
		fmt.Fprintf(l.out, "%s %d more refused signed requests in the last minute were not logged\n", stamp(l.minute.Add(time.Minute)), l.counted)
	}
	l.pairs, l.counted = nil, 0
}

func (s *Server) logRefusal(r *http.Request, sentName string, reason refusalReason) {
	s.refusals.record(requestTime(r), shownMachineName(sentName), reason)
}
