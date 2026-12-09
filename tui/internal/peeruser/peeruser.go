//go:build !windows

package peeruser

import (
	"errors"
	"net"
	"os"
)

var errNotUnix = errors.New("the connection is not a Unix socket")

type Reader func(net.Conn) (uint32, error)

func Current() uint32 { return uint32(os.Getuid()) }

func Read(conn net.Conn) (uint32, error) {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errNotUnix
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var uid uint32
	var inner error
	if err := raw.Control(func(fd uintptr) { uid, inner = peerOf(int(fd)) }); err != nil {
		return 0, err
	}
	return uid, inner
}
