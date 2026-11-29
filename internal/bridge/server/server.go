package server

import (
	"bufio"
	"bytes"
	"io"
	"sync"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const defaultLimit = 15 * time.Second

type Session interface {
	Hello(claims model.BridgeClaims) (model.BridgeHello, error)
	Send(body model.SendBody) (model.SendResponse, error)
	Agents() ([]model.AgentInfo, error)
	Status(request model.StatusRequest) (model.StatusResponse, error)
}

type Clock interface {
	Now() time.Time
	Until(deadline time.Time) <-chan time.Time
}

type Server struct {
	session         Session
	clock           Clock
	limit           time.Duration
	ignored         []string
	identityFlagSet bool
	done            chan struct{}
	closeDone       sync.Once

	writeMu sync.Mutex
	out     io.Writer
	notices io.Writer

	mu        sync.Mutex
	helloDone bool
	ready     bool
	exited    bool
	lastHello *model.BridgeClaims
	held      []*queued
	current   *queued
}

func New(session Session, clock Clock, limit time.Duration, ignored []string, identityFlagSet bool) *Server {
	if limit == 0 {
		limit = defaultLimit
	}
	return &Server{
		session:         session,
		clock:           clock,
		limit:           limit,
		ignored:         ignored,
		identityFlagSet: identityFlagSet,
		done:            make(chan struct{}),
	}
}

func (s *Server) Serve(in io.Reader, out io.Writer, notices io.Writer) error {
	s.attach(out, notices)
	s.noticeIgnored()
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			s.handleLine(line)
		}
		if err != nil {
			s.finish()
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (s *Server) attach(out io.Writer, notices io.Writer) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.out, s.notices = out, notices
}

func (s *Server) Registered(id string) {
	s.write(notification{JSONRPC: version, Method: methodRegistered, Params: map[string]string{"id": id}})
}
