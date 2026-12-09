//go:build !windows

package navigatorserver

import (
	"bufio"
	"net"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

const (
	MaxConnections = 16
	MaxRequestLine = 64
	ReadDeadline   = 2 * time.Second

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
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				handle(conn, options)
			}()
		default:
			conn.Close()
		}
	}
}

func handle(conn net.Conn, options Options) {
	defer conn.Close()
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
