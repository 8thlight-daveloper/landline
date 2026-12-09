//go:build !windows

package peeruser

import (
	"net"
	"path/filepath"
	"testing"
)

func TestReadReturnsTheUserIdOfTheOtherEndOfAUnixSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, _ := listener.Accept()
		accepted <- conn
	}()
	client, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server := <-accepted
	defer server.Close()
	for name, conn := range map[string]net.Conn{"client": client, "server": server} {
		uid, err := Read(conn)
		if err != nil || uid != Current() {
			t.Errorf("%s: %d %v, want %d", name, uid, err, Current())
		}
	}
}

func TestReadRefusesAConnectionThatIsNotAUnixSocket(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	if _, err := Read(left); err == nil {
		t.Error("a pipe has no peer user id")
	}
}
