package server

import (
	"strings"
	"time"
	"unicode"
)

func (s *Server) notice(line string) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.notices == nil {
		return
	}
	_, _ = s.notices.Write([]byte(line + "\n"))
}

func (s *Server) noticeIgnored() {
	if len(s.ignored) == 0 {
		return
	}
	names := make([]string, len(s.ignored))
	for i, name := range s.ignored {
		names[i] = clean(name)
	}
	s.notice("landline-mcp ignores these settings in the bridge: " + strings.Join(names, ", "))
}

func (s *Server) noticeRefusedReport(id string, err error) {
	s.notice("the switchboard refused the report for delivery " + clean(id) + ": " + clean(err.Error()))
}

func (s *Server) noticeGaveUp(id string, wait time.Duration) {
	s.notice("the plugin has not reported delivery " + clean(id) + " for " + wait.String())
}

func clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '‌', '‍', '­':
			return r
		}
		if unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp, unicode.Cf) {
			return ' '
		}
		return r
	}, text)
}
