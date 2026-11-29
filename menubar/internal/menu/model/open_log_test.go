package model

import (
	"strings"
	"testing"
)

func switchboardSubmenu(menu Menu) []Item {
	for _, item := range menu.Items {
		if item.Title == "Switchboard" {
			return item.Children
		}
	}
	return nil
}

func openLogItem(menu Menu) (Item, bool) {
	for _, item := range switchboardSubmenu(menu) {
		if item.Title == "Open Log" {
			return item, true
		}
	}
	return Item{}, false
}

func TestOpenLogFollowsRotateSecretInTheSwitchboardSubmenu(t *testing.T) {
	in := local(true)
	in.LogExists = true
	var titles []string
	for _, item := range switchboardSubmenu(Build(in)) {
		titles = append(titles, item.Title)
	}
	rotate := -1
	for i, title := range titles {
		if title == "Rotate secret…" {
			rotate = i
		}
	}
	if rotate < 0 || rotate+1 >= len(titles) || titles[rotate+1] != "Open Log" {
		t.Fatalf("got %q, want Open Log right after Rotate secret…", titles)
	}
	if want := "  Rotate secret…\n  Open Log\n  ---\n"; !strings.Contains(Build(in).Text(), want) {
		t.Fatalf("the text lacks %q:\n%s", want, Build(in).Text())
	}
}

func TestOpenLogIsEnabledWhenTheLogExistsAndDisabledWhenItDoesNot(t *testing.T) {
	for _, exists := range []bool{true, false} {
		in := local(true)
		in.LogExists = exists
		item, ok := openLogItem(Build(in))
		if !ok || item.Disabled == exists {
			t.Errorf("log exists %v: %+v", exists, item)
		}
	}
}

func TestOpenLogStaysEnabledWhileAServerActionRunsAndWhileTheSwitchboardIsStopped(t *testing.T) {
	busy := local(true)
	busy.Busy = true
	stopped := local(false)
	stoppedAndBusy := local(false)
	stoppedAndBusy.Busy = true
	stoppedWithANotice := local(false)
	stoppedWithANotice.Notice = "Failed: boom"
	landlineMissing := local(true)
	landlineMissing.LandlineFound = false
	for name, in := range map[string]Input{"busy": busy, "stopped": stopped, "stopped and busy": stoppedAndBusy, "stopped with a notice": stoppedWithANotice, "landline not found": landlineMissing} {
		in.LogExists = true
		item, ok := openLogItem(Build(in))
		if !ok || item.Disabled {
			t.Errorf("%s: %+v", name, item)
		}
	}
}

func TestOpenLogIsAbsentForARemoteSwitchboardWhateverTheLogHolds(t *testing.T) {
	for _, exists := range []bool{true, false} {
		for _, reachable := range []bool{true, false} {
			in := local(reachable)
			in.Address, in.Local, in.LogExists = "http://tailnet-mac:8787", false, exists
			menu := Build(in)
			if _, ok := openLogItem(menu); ok || strings.Contains(menu.Text(), "Open Log") {
				t.Errorf("exists %v, reachable %v:\n%s", exists, reachable, menu.Text())
			}
		}
	}
}

func TestOpenLogAsksTheAppToOpenTheLogAndRunsNoCommandAndAsksNoQuestion(t *testing.T) {
	in := local(true)
	in.LogExists = true
	item, _ := openLogItem(Build(in))
	if item.Action.Kind != OpenLog || len(item.Action.Args) != 0 || item.Action.Confirm != "" {
		t.Fatalf("%+v", item.Action)
	}
}

func TestTheNoticeStaysOnTheFirstLineOfTheSwitchboardSubmenuBesideOpenLog(t *testing.T) {
	in := local(true)
	in.LogExists = true
	in.Notice = OpenLogFailure
	first := switchboardSubmenu(Build(in))[0]
	if first.Title != "Failed: could not open the switchboard log" || !first.Disabled {
		t.Fatalf("%+v", first)
	}
}
