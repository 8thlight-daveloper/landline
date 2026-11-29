package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const openLogFailure = "Failed: could not open the switchboard log"

type fakeOpener struct {
	opened []string
	err    error
}

func (f *fakeOpener) Open(path string) error {
	f.opened = append(f.opened, path)
	return f.err
}

func TestTheLogIsSwitchboardOutInTheDataFolderUnderHome(t *testing.T) {
	home := filepath.Join("/", "Users", "alpha")
	if got, want := LogPath(home), filepath.Join(home, ".local", "share", "landline", "switchboard.out"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestOpenLogIsEnabledInTheMenuOnlyWhenThePollFoundTheLogOnALocalSwitchboard(t *testing.T) {
	cases := map[string]struct {
		address   string
		logExists bool
		want      string
	}{
		"local, file exists":  {"http://127.0.0.1:8787", true, "  Rotate secret…\n  Open Log\n"},
		"local, no file":      {"http://127.0.0.1:8787", false, "  Rotate secret…\n  Open Log (disabled)\n"},
		"remote, file exists": {"http://192.0.2.10:8787", true, "  Rotate secret… (disabled)\n  ---\n"},
	}
	for name, c := range cases {
		s := New(c.address, newSession().app)
		s.Apply(Observed{Reachable: true, LandlineFound: true, LogExists: c.logExists})
		if text := s.Menu().Text(); !strings.Contains(text, c.want) {
			t.Errorf("%s: lacks %q:\n%s", name, c.want, text)
		}
	}
}

func TestOpenLogAsksTheOpenerForThePathAndLeavesTheFirstLineAloneWhenItWorks(t *testing.T) {
	s := newSession()
	up := Observed{Reachable: true, LandlineFound: true, LogExists: true}
	s.Apply(up)
	opener := &fakeOpener{}
	s.OpenLog(opener, "/home/alpha/switchboard.out")
	if len(opener.opened) != 1 || opener.opened[0] != "/home/alpha/switchboard.out" {
		t.Fatalf("opened %q", opener.opened)
	}
	if got := firstLine(s); got != "Running at http://127.0.0.1:8787" {
		t.Fatalf("first line %q", got)
	}
}

func TestAFailedOpenShowsTheFailureOnTheFirstLineUntilTheNextSuccessfulPoll(t *testing.T) {
	s := newSession()
	up := Observed{Reachable: true, LandlineFound: true, LogExists: true}
	s.Apply(up)
	s.OpenLog(&fakeOpener{err: errors.New("no application")}, "/home/alpha/switchboard.out")
	if got := firstLine(s); got != openLogFailure {
		t.Fatalf("right after the failure: %q", got)
	}
	s.Apply(Observed{LandlineFound: true, LogExists: true})
	if got := firstLine(s); got != openLogFailure {
		t.Fatalf("an unreachable poll cleared the failure: %q", got)
	}
	s.Apply(up)
	if got := firstLine(s); got != "Running at http://127.0.0.1:8787" {
		t.Fatalf("after one successful poll: %q", got)
	}
}

func TestAFailedOpenNeverShowsTheErrorTheOpenerReturned(t *testing.T) {
	s := newSession()
	s.Apply(Observed{Reachable: true, LandlineFound: true, LogExists: true})
	s.OpenLog(&fakeOpener{err: errors.New("LSApplicationNotFound /Users/alpha")}, "/Users/alpha/switchboard.out")
	if text := s.Menu().Text(); strings.Contains(text, "LSApplicationNotFound") || strings.Contains(text, "/Users/alpha") {
		t.Fatalf("the failure shows the opener's error:\n%s", text)
	}
}

func TestTheLogExistsOnlyWhenThePathIsAFileAndNotWhenItIsAFolderOrMissing(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "switchboard.out")
	if LogExists(file) {
		t.Error("a missing path exists")
	}
	if err := os.WriteFile(file, []byte("started\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !LogExists(file) {
		t.Error("a file does not exist")
	}
	directory := filepath.Join(folder, "other", "switchboard.out")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if LogExists(directory) {
		t.Error("a folder named switchboard.out exists as a log")
	}
}
