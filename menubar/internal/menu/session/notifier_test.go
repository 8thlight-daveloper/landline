package session

import (
	"errors"
	"testing"

	"github.com/8thlight-daveloper/landline/menubar/internal/hubclient"
)

const noCredentialBody = "there is no switchboard credential. Run landline server join <host:port> --code <code>, or set LANDLINE_SECRET"

type fakeNotifier struct{ shown []Notification }

func (f *fakeNotifier) Show(notification Notification) { f.shown = append(f.shown, notification) }

func notifying() (*Session, *fakeNotifier) {
	s, fake := newSession(), &fakeNotifier{}
	s.SetNotifier(fake)
	return s, fake
}

func TestAPollThatEndsInAPersistentRefusalShowsTheNotificationThroughTheInjectedNotifier(t *testing.T) {
	s, fake := notifying()
	s.Apply(refusedPoll(switchboardA, keyOne))
	s.Apply(refusedPoll(switchboardA, keyOne))
	if len(fake.shown) != 1 || fake.shown[0] != (Notification{Title: "Landline", Body: refusedBody}) {
		t.Fatalf("%q", fake.shown)
	}
	if got := firstLine(s); got != "the switchboard refused this machine's key" {
		t.Fatalf("the notice line changed: %q", got)
	}
}

func TestObserveTakesTheReasonAndTheClockDifferenceFromTheKeyRefusal(t *testing.T) {
	clock := Observe(source{agentsErr: hubclient.KeyRefusal{Text: "advice", Reason: "clock", ClockDifference: -40}}, true)
	if clock.RefusalReason != "clock" || clock.ClockDifference != -40 || clock.KeyRefusal != "advice" || clock.Reachable {
		t.Fatalf("%+v", clock)
	}
	refused := Observe(source{agentsErr: hubclient.KeyRefusal{Text: "advice", Reason: "refused"}}, true)
	if refused.RefusalReason != "refused" {
		t.Fatalf("%+v", refused)
	}
	if other := Observe(source{agentsErr: hubclient.ErrNoSecret}, true); other.RefusalReason != "" {
		t.Fatalf("%+v", other)
	}
	if read := Observe(source{}, true); read.RefusalReason != "" || !read.Reachable {
		t.Fatalf("%+v", read)
	}
}

func TestAMenuActionThatFailsWithNoCredentialShowsTheFullNoCredentialMessageEachTime(t *testing.T) {
	s, fake := notifying()
	s.Apply(Observed{Address: switchboardA, NoCredential: true, LandlineFound: true})
	s.NotifyFailure("Failed: exit status 1")
	s.NotifyFailure("Failed: exit status 1")
	want := Notification{Title: "Landline", Body: noCredentialBody}
	if len(fake.shown) != 2 || fake.shown[0] != want || fake.shown[1] != want {
		t.Fatalf("%q", fake.shown)
	}
}

func TestPollingWithNoCredentialAndAFailureWhileACredentialExistsShowNoNotification(t *testing.T) {
	s, fake := notifying()
	s.Apply(Observed{Address: switchboardA, NoCredential: true, LandlineFound: true})
	s.Apply(Observed{Address: switchboardA, NoCredential: true, LandlineFound: true})
	s.Apply(unreachablePoll(switchboardA, keyOne))
	s.NotifyFailure("Failed: " + noCredentialBody)
	s.Notify("Codex set up. Start a new session.")
	if len(fake.shown) != 0 {
		t.Fatalf("%q", fake.shown)
	}
}

func TestASessionWithNoNotifierShowsNothingAndFailsNowhere(t *testing.T) {
	s := newSession()
	s.Apply(refusedPoll(switchboardA, keyOne))
	s.Apply(Observed{Address: switchboardA, NoCredential: true})
	s.NotifyFailure("Failed: exit status 1")
	if got := firstLine(s); got != "No switchboard credential" {
		t.Fatalf("%q", got)
	}
}

func TestAFailedOpenOfTheLogShowsNoCredentialNoticeAndNoNotificationWhateverTheCredentialState(t *testing.T) {
	for name, observed := range map[string]Observed{
		"no credential": {Address: switchboardA, NoCredential: true, LandlineFound: true, LogExists: true},
		"a credential":  {Address: switchboardA, Credential: keyOne, Reachable: true, LandlineFound: true, LogExists: true},
	} {
		s, fake := notifying()
		s.Apply(observed)
		s.OpenLog(&fakeOpener{err: errors.New("no application")}, "/home/alpha/switchboard.out")
		if got := firstLine(s); got != openLogFailure {
			t.Errorf("%s: first line %q, want %q", name, got, openLogFailure)
		}
		if len(fake.shown) != 0 {
			t.Errorf("%s: notified %q", name, fake.shown)
		}
	}
}

type digestSource struct {
	source
	digest string
}

func (d digestSource) CredentialDigest() string { return d.digest }

func TestObserveCopiesTheCredentialDigestOfASourceThatHasOneAndLeavesItEmptyOtherwise(t *testing.T) {
	if got := Observe(digestSource{digest: "digest-one"}, true).Credential; got != "digest-one" {
		t.Errorf("got %q", got)
	}
	if got := Observe(digestSource{source: source{agentsErr: hubclient.ErrNoSecret}, digest: "digest-two"}, true).Credential; got != "digest-two" {
		t.Errorf("a failed poll: got %q", got)
	}
	if got := Observe(source{}, true).Credential; got != "" {
		t.Errorf("a source without a digest: got %q", got)
	}
}
