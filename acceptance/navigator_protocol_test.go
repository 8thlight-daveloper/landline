package acceptance

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

const protocolInstance = "rex-1"

func dialNavigator(t *testing.T, path string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func readsNothingWithin(conn net.Conn, within time.Duration) (string, error) {
	conn.SetReadDeadline(time.Now().Add(within))
	data, err := io.ReadAll(conn)
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return string(data), err
	}
	return string(data), nil
}

func isANoneReply(data string) bool {
	var reply map[string]any
	return strings.HasSuffix(data, "\n") && json.Unmarshal([]byte(data), &reply) == nil && reply["status"] == "none"
}

func (n *navigatorWorld) startProtocolNavigator() string {
	n.t.Helper()
	n.registerClaims("team", "a1")
	n.startNavigator(protocolInstance, "a1")
	return socketOf(n.home, protocolInstance)
}

func TestARawClientThatSendsSelectionGetsTheReplyAndBogusGetsTheUnknownRequestError(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	path := n.startProtocolNavigator()
	asked := dialNavigator(t, path)
	asked.Write([]byte("selection\n"))
	if data, err := readsNothingWithin(asked, 3*time.Second); err != nil || !isANoneReply(data) {
		t.Errorf("selection: %q %v", data, err)
	}
	bogus := dialNavigator(t, path)
	bogus.Write([]byte("bogus\n"))
	if data, err := readsNothingWithin(bogus, 3*time.Second); err != nil || data != "{\"error\":\"unknown request\"}\n" {
		t.Errorf("bogus: %q %v", data, err)
	}
}

func TestALineOverSixtyFourBytesOrWithNoNewlineGetsNoReplyAndTheNavigatorKeepsServing(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	path := n.startProtocolNavigator()
	tooLong := dialNavigator(t, path)
	tooLong.Write([]byte(strings.Repeat("s", 200) + "\n"))
	if data, _ := readsNothingWithin(tooLong, 4*time.Second); data != "" {
		t.Errorf("a line over 64 bytes got %q", data)
	}
	noNewline := dialNavigator(t, path)
	noNewline.Write([]byte("selection"))
	if data, _ := readsNothingWithin(noNewline, 4*time.Second); data != "" {
		t.Errorf("a line with no newline got %q", data)
	}
	n.expectBare(protocolInstance, 3, "")
}

func TestTheSeventeenthSimultaneousConnectionIsClosedAtOnceWithNoBytesAndASlotFreesWhenOneCloses(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	path := n.startProtocolNavigator()
	var held []net.Conn
	for count := 0; count < 16; count++ {
		held = append(held, dialNavigator(t, path))
	}
	extra := dialNavigator(t, path)
	extra.Write([]byte("selection\n"))
	start := time.Now()
	data, err := readsNothingWithin(extra, 1500*time.Millisecond)
	if err != nil || data != "" || time.Since(start) > time.Second {
		t.Errorf("the extra connection got %q after %s, err %v, and was not closed at once", data, time.Since(start), err)
	}
	held[0].Close()
	eventually(t, "a freed slot to serve a connection", func() bool {
		freed := dialNavigator(t, path)
		freed.Write([]byte("selection\n"))
		data, err := readsNothingWithin(freed, time.Second)
		return err == nil && isANoneReply(data)
	})
	sixteenth := held[15]
	sixteenth.Write([]byte("selection\n"))
	if data, err := readsNothingWithin(sixteenth, time.Second); err != nil || !isANoneReply(data) {
		t.Errorf("the sixteenth connection was not served: %q %v", data, err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error(err)
	}
}
