//go:build !windows

package main

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/8thlight-daveloper/landline/tui/internal/hubclient"
	"github.com/8thlight-daveloper/landline/tui/internal/instance"
	"github.com/8thlight-daveloper/landline/tui/internal/navigatorfiles"
	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

func shortHome(t *testing.T) (string, instance.Paths) {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "nm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	return home, instance.PathsFor(home, "rex-1")
}

func TestAFailedConnectReleasesTheClaimSoTheNextNavigatorStarts(t *testing.T) {
	home, paths := shortHome(t)
	var stderr bytes.Buffer
	claim, client, code := claimThenConnect(home, paths, func() (*hubclient.Client, int) { return nil, 1 }, &stderr)
	if claim != nil || client != nil || code != 1 {
		t.Fatalf("%v %v %d", claim, client, code)
	}
	if _, err := os.Lstat(paths.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the socket is left behind: %v", err)
	}
	next, err := navigatorfiles.Take(home, paths, peeruser.Current())
	if err != nil {
		t.Fatalf("the lock is still held: %v", err)
	}
	next.Release()
}

func TestTheFileChecksRunBeforeTheConnect(t *testing.T) {
	home, paths := shortHome(t)
	first, err := navigatorfiles.Take(home, paths, peeruser.Current())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	var stderr bytes.Buffer
	called := false
	claim, _, code := claimThenConnect(home, paths, func() (*hubclient.Client, int) { called = true; return nil, 1 }, &stderr)
	if claim != nil || code != 1 || called {
		t.Errorf("claim %v code %d connect called %v", claim, code, called)
	}
	if stderr.Len() == 0 {
		t.Error("no message for the second navigator")
	}
}

func TestASuccessfulConnectKeepsTheClaimHeldUntilItIsReleased(t *testing.T) {
	home, paths := shortHome(t)
	var stderr bytes.Buffer
	claim, client, code := claimThenConnect(home, paths, func() (*hubclient.Client, int) { return hubclient.NewWith("http://hub:1", hubclient.Credential{}), 0 }, &stderr)
	if claim == nil || client == nil || code != 0 {
		t.Fatalf("%v %v %d", claim, client, code)
	}
	if _, err := navigatorfiles.Take(home, paths, peeruser.Current()); !errors.Is(err, navigatorfiles.ErrRunning) {
		t.Errorf("a second take: %v", err)
	}
	claim.Release()
}
