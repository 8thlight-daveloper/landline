//go:build !windows

package navigatorserver

import (
	"bufio"
	"errors"
	"net"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

const (
	MaxConnections = 16
	MaxRequestLine = 64
	ReadDeadline   = 2 * time.Second
	firstBackoff   = 5 * time.Millisecond
	longestBackoff = time.Second

	selectionRequest = "selection"
	unknownRequest   = "{\"error\":\"unknown request\"}\n"
)

type Options struct {
	Answer         func() []byte
	UID            uint32
	PeerUID        peeruser.Reader
	MaxConnections int
	Deadline       time.Duration
}

func Defaults(answer func() []byte) Options {
	return Options{Answer: answer, UID: peeruser.Current(), PeerUID: peeruser.Read, MaxConnections: MaxConnections, Deadline: ReadDeadline}
}

func Serve(listener net.Listener, options Options) {
	slots := make(chan struct{}, options.MaxConnections)
	var backoff time.Duration
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			backoff = nextBackoff(backoff)
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		select {
		case slots <- struct{}{}:
			go serveConn(conn, slots, options)
		default:
			conn.Close()
		}
	}
}

func nextBackoff(previous time.Duration) time.Duration {
	if previous == 0 {
		return firstBackoff
	}
	return min(previous*2, longestBackoff)
}

func serveConn(conn net.Conn, slots chan struct{}, options Options) {
	defer conn.Close()
	defer func() { <-slots }()
	handle(conn, options)
}

func handle(conn net.Conn, options Options) {
	if uid, err := options.PeerUID(conn); err != nil || uid != options.UID {
		return
	}
	if err := conn.SetDeadline(time.Now().Add(options.Deadline)); err != nil {
		return
	}
	request, ok := readLine(conn)
	if !ok {
		return
	}
	if request != selectionRequest {
		conn.Write([]byte(unknownRequest))
		return
	}
	conn.Write(append(options.Answer(), '\n'))
}

func readLine(conn net.Conn) (string, bool) {
	reader := bufio.NewReaderSize(conn, MaxRequestLine)
	line := make([]byte, 0, MaxRequestLine)
	for len(line) < MaxRequestLine {
		next, err := reader.ReadByte()
		if err != nil {
			return "", false
		}
		if next == '\n' {
			return string(line), true
		}
		line = append(line, next)
	}
	return "", false
}
