package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	rotateThenOpenLogEnabled         = "\n  Rotate secret…\n  Open Log\n  ---\n"
	rotateThenOpenLogDisabled        = "\n  Rotate secret… (disabled)\n  Open Log (disabled)\n  ---\n"
	runningRotateThenOpenLogDisabled = "\n  Rotate secret…\n  Open Log (disabled)\n  ---\n"
	rotateThenOpenLogAbsent          = "\n  Rotate secret… (disabled)\n  ---\n"
)

func writeSwitchboardLog(t *testing.T, rig menubarRig) {
	t.Helper()
	folder := filepath.Join(rig.home, ".local", "share", "landline")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "switchboard.out"), []byte("started\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMenuTextShowsOpenLogDisabledForALocalSwitchboardWhenTheLogFileDoesNotExist(t *testing.T) {
	t.Parallel()
	flags := defaultFlags(t)
	dead := deadAddress(t)
	want := expectedMenu("jack dimmed", unreachableHead(), localSwitchboard(dead, false, "Switchboard (build unknown)"), menubarBuildLine(releaseVersion(t), ""))
	got := newMenubarRig(t, flags, dead, landlineNextToBinary).menu(t)
	if got != want || !strings.Contains(got, "\n  Rotate secret… (disabled)\n  Open Log (disabled)\n  ---\n") {
		t.Errorf("stopped:\n%s\nwant:\n%s", got, want)
	}
	fake := newFakeSwitchboard(t, "127.0.0.1", []any{}, 200, fakeBuild(menubarVersion, "", ""))
	if got := newMenubarRig(t, flags, fake.url, landlineNextToBinary).menu(t); !strings.Contains(got, runningRotateThenOpenLogDisabled) {
		t.Errorf("running:\n%s", got)
	}
}

func TestMenuTextShowsOpenLogEnabledAfterRotateSecretWhenTheLogFileExistsWhetherTheSwitchboardRunsOrIsStopped(t *testing.T) {
	t.Parallel()
	flags := defaultFlags(t)
	dead := deadAddress(t)
	stopped := newMenubarRig(t, flags, dead, landlineNextToBinary)
	writeSwitchboardLog(t, stopped)
	sb := localSwitchboard(dead, false, "Switchboard (build unknown)")
	sb.logExists = true
	want := expectedMenu("jack dimmed", unreachableHead(), sb, menubarBuildLine(releaseVersion(t), ""))
	if got := stopped.menu(t); got != want || !strings.Contains(got, "\n  Restart (disabled)\n  Rotate secret… (disabled)\n  Open Log\n  ---\n") {
		t.Errorf("stopped:\n%s\nwant:\n%s", got, want)
	}
	fake := newFakeSwitchboard(t, "127.0.0.1", []any{}, 200, fakeBuild(menubarVersion, "", ""))
	running := newMenubarRig(t, flags, fake.url, landlineNextToBinary)
	writeSwitchboardLog(t, running)
	if got := running.menu(t); !strings.Contains(got, rotateThenOpenLogEnabled) {
		t.Errorf("running:\n%s", got)
	}
}

func TestMenuTextLeavesOutOpenLogForARemoteSwitchboardEvenWhenALogFileExistsHere(t *testing.T) {
	t.Parallel()
	remote := "http://" + unownedAddress + ":8787"
	rig := newMenubarRig(t, defaultFlags(t), remote, landlineNextToBinary)
	writeSwitchboardLog(t, rig)
	want := expectedMenu("jack dimmed", unreachableHead(), remoteItemsFor(remote), menubarBuildLine(releaseVersion(t), ""))
	got := rig.menu(t)
	if got != want || strings.Contains(got, "Open Log") || !strings.Contains(got, rotateThenOpenLogAbsent) {
		t.Errorf("remote:\n%s\nwant:\n%s", got, want)
	}
}

func TestMenuTextDoesNotCreateOrChangeTheLogFileItChecks(t *testing.T) {
	t.Parallel()
	dead := deadAddress(t)
	rig := newMenubarRig(t, defaultFlags(t), dead, landlineNextToBinary)
	rig.menu(t)
	log := filepath.Join(rig.home, ".local", "share", "landline", "switchboard.out")
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("the menu text left %s behind: %v", log, err)
	}
	writeSwitchboardLog(t, rig)
	rig.menu(t)
	if got, err := os.ReadFile(log); err != nil || string(got) != "started\n" {
		t.Fatalf("the menu text changed the log: %q %v", got, err)
	}
}

func TestMenuTextShowsOpenLogDisabledWhenSwitchboardOutIsAFolder(t *testing.T) {
	t.Parallel()
	dead := deadAddress(t)
	rig := newMenubarRig(t, defaultFlags(t), dead, landlineNextToBinary)
	if err := os.MkdirAll(filepath.Join(rig.home, ".local", "share", "landline", "switchboard.out"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := rig.menu(t); !strings.Contains(got, rotateThenOpenLogDisabled) {
		t.Errorf("a folder named switchboard.out:\n%s", got)
	}
}
