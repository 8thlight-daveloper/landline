package opencode

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fakeOpencode(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestTheDefaultWakerRunsOpencodeOnThePathWithTheFiveArguments(t *testing.T) {
	dir := fakeOpencode(t, "printf '%s\\0' \"$@\" > \"$(dirname \"$0\")/args\"\n")

	if err := newDefault().Wake("ses_A1", text); err != nil {
		t.Fatalf("Wake = %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatalf("opencode did not run: %v", err)
	}
	args := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(args) != 5 || !reflect.DeepEqual(args[:4], []string{"api", "POST", "/api/session/ses_A1/prompt", "-d"}) || !strings.Contains(args[4], `"queue"`) {
		t.Fatalf("args = %q", args)
	}
}

func TestTheDefaultWakerReadsSessionNotFoundErrorFromStandardError(t *testing.T) {
	fakeOpencode(t, "echo 'SessionNotFoundError: no session ses_A1' >&2\nexit 1\n")

	err := newDefault().Wake("ses_A1", text)

	if !errors.Is(err, errSessionNotFound) || err.Error() != "SessionNotFoundError: no session ses_A1" {
		t.Fatalf("Wake = %v, want the not-found result with opencode's text", err)
	}
}

func TestTheDefaultWakerReadsSessionNotFoundErrorFromStandardOutput(t *testing.T) {
	fakeOpencode(t, "echo 'SessionNotFoundError: no session ses_A1'\nexit 1\n")

	err := newDefault().Wake("ses_A1", text)

	if !errors.Is(err, errSessionNotFound) || err.Error() != "SessionNotFoundError: no session ses_A1" {
		t.Fatalf("Wake = %v, want the not-found result with opencode's text", err)
	}
}

func TestTheDefaultWakerKeepsBothStreamsOfAFailedRun(t *testing.T) {
	fakeOpencode(t, "echo 'request failed'\necho 'connect ECONNREFUSED' >&2\nexit 1\n")

	err := newDefault().Wake("ses_A1", text)

	if err == nil || !strings.Contains(err.Error(), "request failed") || !strings.Contains(err.Error(), "connect ECONNREFUSED") {
		t.Fatalf("Wake = %v, want both lines", err)
	}
}

func TestTheDefaultWakerReportsAFailedRunWithItsOutput(t *testing.T) {
	fakeOpencode(t, "echo 'connect ECONNREFUSED' >&2\nexit 1\n")

	err := newDefault().Wake("ses_A1", text)

	if err == nil || err.Error() != "connect ECONNREFUSED" || errors.Is(err, errSessionNotFound) {
		t.Fatalf("Wake = %v, want the trimmed output", err)
	}
}

func hungOpencode(t *testing.T) {
	t.Helper()
	dir := fakeOpencode(t, "read _ < \"$(dirname \"$0\")/fifo\"\n")
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.WriteString("done\n")
			f.Close()
		}
	})
}

func TestAHungOpencodeIsStoppedAtTheLimit(t *testing.T) {
	hungOpencode(t)
	done := make(chan error, 1)

	go func() { done <- newWithin(300*time.Millisecond).Wake("ses_A1", text) }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("Wake = nil, want an error for a hung opencode")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("Wake did not return within 5 seconds of a 300ms limit")
	}
}

func TestTheDefaultWakerStopsAHungOpencodeAfterFifteenSeconds(t *testing.T) {
	hungOpencode(t)
	started := time.Now()
	done := make(chan error, 1)

	go func() { done <- newDefault().Wake("ses_A1", text) }()

	select {
	case err := <-done:
		elapsed := time.Since(started)
		if err == nil || elapsed < 14*time.Second || elapsed > 20*time.Second {
			t.Fatalf("Wake = %v after %v, want an error after about 15 seconds", err, elapsed)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("Wake did not return within 20 seconds")
	}
}
