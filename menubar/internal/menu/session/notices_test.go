package session

import (
	"reflect"
	"testing"
)

const (
	switchboardA = "http://127.0.0.1:8787"
	switchboardB = "http://192.0.2.10:8787"
	keyOne       = "machine alpha, key one"
	keyTwo       = "machine alpha, key two"

	clockAheadBody  = "This Mac's clock is 40 seconds ahead of the switchboard's, so the switchboard refuses its machine key. Set the clock."
	clockBehindBody = "This Mac's clock is 75 seconds behind the switchboard's, so the switchboard refuses its machine key. Set the clock."
	refusedBody     = "The switchboard refuses this Mac's machine key. Its log on the switchboard's machine says why. If this Mac was revoked, join again with a new invite code."
)

func refusedPoll(address, credential string) Observed {
	return Observed{Address: address, Credential: credential, RefusalReason: "refused", KeyRefusal: "the switchboard refused this machine's key"}
}

func clockPoll(address, credential string, difference int64) Observed {
	return Observed{Address: address, Credential: credential, RefusalReason: "clock", ClockDifference: difference, KeyRefusal: "the clock of this machine differs"}
}

func readPoll(address, credential string) Observed {
	return Observed{Address: address, Credential: credential, Reachable: true}
}

func unreachablePoll(address, credential string) Observed {
	return Observed{Address: address, Credential: credential}
}

func feed(polls ...Observed) [][]Notification {
	var notices Notices
	var out [][]Notification
	for _, poll := range polls {
		var shown []Notification
		notices, shown = notices.Poll(poll)
		out = append(out, shown)
	}
	return out
}

func landline(body string) []Notification { return []Notification{{Title: "Landline", Body: body}} }

func expect(t *testing.T, name string, got [][]Notification, want ...[]Notification) {
	t.Helper()
	for i := range got {
		if len(got[i]) == 0 {
			got[i] = nil
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %q, want %q", name, got, want)
	}
}

func TestARefusedAnswerThatEndedTheRetriesNotifiesOnceWithTheTitleLandlineAndTheRefusedText(t *testing.T) {
	got := feed(refusedPoll(switchboardA, keyOne), refusedPoll(switchboardA, keyOne), refusedPoll(switchboardA, keyOne))
	expect(t, "refused", got, landline(refusedBody), nil, nil)
}

func TestAClockAnswerNotifiesOnTheSecondPollInARowAheadWhenTheDifferenceIsPositive(t *testing.T) {
	got := feed(clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyOne, 40))
	expect(t, "ahead", got, nil, landline(clockAheadBody), nil)
}

func TestAClockAnswerNamesBehindAndTheSecondsWithoutASignWhenTheDifferenceIsNegative(t *testing.T) {
	got := feed(clockPoll(switchboardA, keyOne, -75), clockPoll(switchboardA, keyOne, -75))
	expect(t, "behind", got, nil, landline(clockBehindBody))
}

func TestAnyOtherOutcomeBetweenTwoClockAnswersStartsTheCountAgain(t *testing.T) {
	others := map[string]Observed{
		"read":          readPoll(switchboardA, keyOne),
		"unreachable":   unreachablePoll(switchboardA, keyOne),
		"no credential": {Address: switchboardA, Credential: keyOne, NoCredential: true},
		"redirect":      {Address: switchboardA, Credential: keyOne, Failure: "the switchboard at x answered with a redirect"},
		"refused":       refusedPoll(switchboardA, keyOne),
	}
	for name, between := range others {
		got := feed(clockPoll(switchboardA, keyOne, 40), between, clockPoll(switchboardA, keyOne, 40))
		for i, shown := range got {
			for _, each := range shown {
				if each.Body == clockAheadBody {
					t.Errorf("%s: poll %d notified of the clock after an outcome between the two", name, i+1)
				}
			}
		}
	}
}

func TestAfterAnOtherOutcomeTwoMoreClockAnswersInARowNotify(t *testing.T) {
	got := feed(clockPoll(switchboardA, keyOne, 40), unreachablePoll(switchboardA, keyOne), clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyOne, 40))
	expect(t, "count restarted", got, nil, nil, nil, landline(clockAheadBody))
}

func TestAClockDifferenceThatChangesFromFortyToFortyOneIsTheSameProblemAndNotifiesOnce(t *testing.T) {
	got := feed(
		clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyOne, 40),
		clockPoll(switchboardA, keyOne, 41), clockPoll(switchboardA, keyOne, 41), clockPoll(switchboardA, keyOne, 41),
	)
	expect(t, "40 to 41", got, nil, landline(clockAheadBody), nil, nil, nil)
}

func TestAReadOrARegistrationEndsTheProblemSoANewPersistentRefusalNotifiesAgain(t *testing.T) {
	refused := refusedPoll(switchboardA, keyOne)
	got := feed(refused, readPoll(switchboardA, keyOne), refused)
	expect(t, "refused", got, landline(refusedBody), nil, landline(refusedBody))
	clock := clockPoll(switchboardA, keyOne, 40)
	got = feed(clock, clock, readPoll(switchboardA, keyOne), clock, clock)
	expect(t, "clock", got, nil, landline(clockAheadBody), nil, nil, landline(clockAheadBody))
}

func TestAnOutcomeThatIsNeitherAReadNorARegistrationDoesNotEndTheProblem(t *testing.T) {
	refused := refusedPoll(switchboardA, keyOne)
	got := feed(refused, unreachablePoll(switchboardA, keyOne), refused)
	expect(t, "unreachable between", got, landline(refusedBody), nil, nil)
}

func TestANewAddressStartsANewProblem(t *testing.T) {
	got := feed(refusedPoll(switchboardA, keyOne), refusedPoll(switchboardB, keyOne))
	expect(t, "address", got, landline(refusedBody), landline(refusedBody))
}

func TestANewCredentialStartsANewProblem(t *testing.T) {
	got := feed(refusedPoll(switchboardA, keyOne), refusedPoll(switchboardA, keyTwo))
	expect(t, "credential", got, landline(refusedBody), landline(refusedBody))
}

func TestTwoReasonsAtOneAddressAreTwoProblems(t *testing.T) {
	refused, clock := refusedPoll(switchboardA, keyOne), clockPoll(switchboardA, keyOne, 40)
	got := feed(refused, clock, clock)
	expect(t, "both", got, landline(refusedBody), nil, landline(clockAheadBody))
}

func TestPollingNeverNotifiesForNoCredentialOrForAnyOutcomeThatIsNotARefusal(t *testing.T) {
	polls := []Observed{
		{Address: switchboardA, NoCredential: true},
		{Address: switchboardA, NoCredential: true},
		unreachablePoll(switchboardA, keyOne),
		readPoll(switchboardA, keyOne),
		{Address: switchboardA, Failure: "the switchboard at x answered with a redirect"},
	}
	for i, shown := range feed(polls...) {
		if len(shown) != 0 {
			t.Errorf("poll %d showed %q", i+1, shown)
		}
	}
}

func TestTheRuleKeepsNoStateOutsideItsValueSoARestartNotifiesAgain(t *testing.T) {
	var first Notices
	first, shown := first.Poll(refusedPoll(switchboardA, keyOne))
	if len(shown) != 1 {
		t.Fatalf("first run: %q", shown)
	}
	if _, again := first.Poll(refusedPoll(switchboardA, keyOne)); len(again) != 0 {
		t.Fatalf("the same value notified twice: %q", again)
	}
	var restarted Notices
	if _, shown := restarted.Poll(refusedPoll(switchboardA, keyOne)); len(shown) != 1 {
		t.Fatalf("a fresh value did not notify: %q", shown)
	}
}

func TestTheNumberOfTheClockDifferenceIsNotPartOfTheProblemSoFortyToMinusFortyNotifiesOnce(t *testing.T) {
	got := feed(
		clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyOne, 40),
		clockPoll(switchboardA, keyOne, -40), clockPoll(switchboardA, keyOne, -40),
	)
	expect(t, "40 to -40", got, nil, landline(clockAheadBody), nil, nil)
}

func TestRefusedThenClockThenRefusedWithNoReadBetweenNotifiesForTheFirstTwoOnly(t *testing.T) {
	refused, clock := refusedPoll(switchboardA, keyOne), clockPoll(switchboardA, keyOne, 40)
	got := feed(refused, clock, clock, refused)
	expect(t, "r c c r", got, landline(refusedBody), nil, landline(clockAheadBody), nil)
}

func TestAnotherAddressRestartsTheClockCount(t *testing.T) {
	got := feed(clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardB, keyOne, 40), clockPoll(switchboardB, keyOne, 40))
	expect(t, "address", got, nil, nil, landline(clockAheadBody))
}

func TestAChangedCredentialInTheMiddleOfAClockCountRestartsIt(t *testing.T) {
	got := feed(clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyTwo, 40), clockPoll(switchboardA, keyTwo, 40))
	expect(t, "credential", got, nil, nil, landline(clockAheadBody))
}

func TestAnUnreachablePollAfterANotifiedClockPairRestartsTheCountButTheProblemStaysNotified(t *testing.T) {
	clock := clockPoll(switchboardA, keyOne, 40)
	got := feed(clock, clock, unreachablePoll(switchboardA, keyOne), clock, clock)
	expect(t, "after a pair", got, nil, landline(clockAheadBody), nil, nil, nil)
}

func TestAChangedCredentialMakesANewProblemWhoseClockPairNotifiesAgain(t *testing.T) {
	got := feed(
		clockPoll(switchboardA, keyOne, 40), clockPoll(switchboardA, keyOne, 40),
		clockPoll(switchboardA, keyTwo, 40), clockPoll(switchboardA, keyTwo, 40),
	)
	expect(t, "new credential", got, nil, landline(clockAheadBody), nil, landline(clockAheadBody))
}

func TestTheRuleFollowsTheReasonAndNeverTheAdviceText(t *testing.T) {
	refusedWithClockText := refusedPoll(switchboardA, keyOne)
	refusedWithClockText.KeyRefusal = "the clock of this machine runs 40 seconds ahead of the switchboard's. Set the clock"
	clockWithGenericText := clockPoll(switchboardA, keyOne, 40)
	clockWithGenericText.KeyRefusal = "the switchboard refused this machine's key. The shared secret may have been rotated"
	expect(t, "refused", feed(refusedWithClockText, refusedWithClockText), landline(refusedBody), nil)
	expect(t, "clock", feed(clockWithGenericText, clockWithGenericText), nil, landline(clockAheadBody))
}

func TestPollingTheSameValueTwiceWithTheSameObservedGivesTheSameResultAndLeavesTheReceiverAlone(t *testing.T) {
	var notices Notices
	before := notices
	poll := clockPoll(switchboardA, keyOne, 40)
	afterOne, _ := notices.Poll(poll)
	firstValue, firstShown := afterOne.Poll(poll)
	secondValue, secondShown := afterOne.Poll(poll)
	if !reflect.DeepEqual(firstValue, secondValue) || !reflect.DeepEqual(firstShown, secondShown) || len(firstShown) != 1 {
		t.Fatalf("%+v %q then %+v %q", firstValue, firstShown, secondValue, secondShown)
	}
	if !reflect.DeepEqual(notices, before) {
		t.Fatalf("the receiver changed: %+v", notices)
	}
}
