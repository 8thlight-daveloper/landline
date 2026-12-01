package session

import (
	"reflect"
	"testing"
)

const (
	serverA = "http://127.0.0.1:8787"
	serverB = "http://192.0.2.10:8787"
	keyOne  = "machine alpha, key one"
	keyTwo  = "machine alpha, key two"

	clockAheadBody  = "This Mac's clock is 40 seconds ahead of the server's, so the server refuses its machine key. Set the clock."
	clockBehindBody = "This Mac's clock is 75 seconds behind the server's, so the server refuses its machine key. Set the clock."
	refusedBody     = "The server refuses this Mac's machine key. Its log on the server's machine says why. If this Mac was revoked, join again with a new invite code."
)

func refusedPoll(address, credential string) Observed {
	return Observed{Address: address, Credential: credential, RefusalReason: "refused", KeyRefusal: "the server refused this machine's key"}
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
	got := feed(refusedPoll(serverA, keyOne), refusedPoll(serverA, keyOne), refusedPoll(serverA, keyOne))
	expect(t, "refused", got, landline(refusedBody), nil, nil)
}

func TestAClockAnswerNotifiesOnTheSecondPollInARowAheadWhenTheDifferenceIsPositive(t *testing.T) {
	got := feed(clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyOne, 40))
	expect(t, "ahead", got, nil, landline(clockAheadBody), nil)
}

func TestAClockAnswerNamesBehindAndTheSecondsWithoutASignWhenTheDifferenceIsNegative(t *testing.T) {
	got := feed(clockPoll(serverA, keyOne, -75), clockPoll(serverA, keyOne, -75))
	expect(t, "behind", got, nil, landline(clockBehindBody))
}

func TestAnyOtherOutcomeBetweenTwoClockAnswersStartsTheCountAgain(t *testing.T) {
	others := map[string]Observed{
		"read":          readPoll(serverA, keyOne),
		"unreachable":   unreachablePoll(serverA, keyOne),
		"no credential": {Address: serverA, Credential: keyOne, NoCredential: true},
		"redirect":      {Address: serverA, Credential: keyOne, Failure: "the server at x answered with a redirect"},
		"refused":       refusedPoll(serverA, keyOne),
	}
	for name, between := range others {
		got := feed(clockPoll(serverA, keyOne, 40), between, clockPoll(serverA, keyOne, 40))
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
	got := feed(clockPoll(serverA, keyOne, 40), unreachablePoll(serverA, keyOne), clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyOne, 40))
	expect(t, "count restarted", got, nil, nil, nil, landline(clockAheadBody))
}

func TestAClockDifferenceThatChangesFromFortyToFortyOneIsTheSameProblemAndNotifiesOnce(t *testing.T) {
	got := feed(
		clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyOne, 40),
		clockPoll(serverA, keyOne, 41), clockPoll(serverA, keyOne, 41), clockPoll(serverA, keyOne, 41),
	)
	expect(t, "40 to 41", got, nil, landline(clockAheadBody), nil, nil, nil)
}

func TestAReadOrARegistrationEndsTheProblemSoANewPersistentRefusalNotifiesAgain(t *testing.T) {
	refused := refusedPoll(serverA, keyOne)
	got := feed(refused, readPoll(serverA, keyOne), refused)
	expect(t, "refused", got, landline(refusedBody), nil, landline(refusedBody))
	clock := clockPoll(serverA, keyOne, 40)
	got = feed(clock, clock, readPoll(serverA, keyOne), clock, clock)
	expect(t, "clock", got, nil, landline(clockAheadBody), nil, nil, landline(clockAheadBody))
}

func TestAnOutcomeThatIsNeitherAReadNorARegistrationDoesNotEndTheProblem(t *testing.T) {
	refused := refusedPoll(serverA, keyOne)
	got := feed(refused, unreachablePoll(serverA, keyOne), refused)
	expect(t, "unreachable between", got, landline(refusedBody), nil, nil)
}

func TestANewAddressStartsANewProblem(t *testing.T) {
	got := feed(refusedPoll(serverA, keyOne), refusedPoll(serverB, keyOne))
	expect(t, "address", got, landline(refusedBody), landline(refusedBody))
}

func TestANewCredentialStartsANewProblem(t *testing.T) {
	got := feed(refusedPoll(serverA, keyOne), refusedPoll(serverA, keyTwo))
	expect(t, "credential", got, landline(refusedBody), landline(refusedBody))
}

func TestTwoReasonsAtOneAddressAreTwoProblems(t *testing.T) {
	refused, clock := refusedPoll(serverA, keyOne), clockPoll(serverA, keyOne, 40)
	got := feed(refused, clock, clock)
	expect(t, "both", got, landline(refusedBody), nil, landline(clockAheadBody))
}

func TestPollingNeverNotifiesForNoCredentialOrForAnyOutcomeThatIsNotARefusal(t *testing.T) {
	polls := []Observed{
		{Address: serverA, NoCredential: true},
		{Address: serverA, NoCredential: true},
		unreachablePoll(serverA, keyOne),
		readPoll(serverA, keyOne),
		{Address: serverA, Failure: "the server at x answered with a redirect"},
	}
	for i, shown := range feed(polls...) {
		if len(shown) != 0 {
			t.Errorf("poll %d showed %q", i+1, shown)
		}
	}
}

func TestTheRuleKeepsNoStateOutsideItsValueSoARestartNotifiesAgain(t *testing.T) {
	var first Notices
	first, shown := first.Poll(refusedPoll(serverA, keyOne))
	if len(shown) != 1 {
		t.Fatalf("first run: %q", shown)
	}
	if _, again := first.Poll(refusedPoll(serverA, keyOne)); len(again) != 0 {
		t.Fatalf("the same value notified twice: %q", again)
	}
	var restarted Notices
	if _, shown := restarted.Poll(refusedPoll(serverA, keyOne)); len(shown) != 1 {
		t.Fatalf("a fresh value did not notify: %q", shown)
	}
}

func TestTheNumberOfTheClockDifferenceIsNotPartOfTheProblemSoFortyToMinusFortyNotifiesOnce(t *testing.T) {
	got := feed(
		clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyOne, 40),
		clockPoll(serverA, keyOne, -40), clockPoll(serverA, keyOne, -40),
	)
	expect(t, "40 to -40", got, nil, landline(clockAheadBody), nil, nil)
}

func TestRefusedThenClockThenRefusedWithNoReadBetweenNotifiesForTheFirstTwoOnly(t *testing.T) {
	refused, clock := refusedPoll(serverA, keyOne), clockPoll(serverA, keyOne, 40)
	got := feed(refused, clock, clock, refused)
	expect(t, "r c c r", got, landline(refusedBody), nil, landline(clockAheadBody), nil)
}

func TestAnotherAddressRestartsTheClockCount(t *testing.T) {
	got := feed(clockPoll(serverA, keyOne, 40), clockPoll(serverB, keyOne, 40), clockPoll(serverB, keyOne, 40))
	expect(t, "address", got, nil, nil, landline(clockAheadBody))
}

func TestAChangedCredentialInTheMiddleOfAClockCountRestartsIt(t *testing.T) {
	got := feed(clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyTwo, 40), clockPoll(serverA, keyTwo, 40))
	expect(t, "credential", got, nil, nil, landline(clockAheadBody))
}

func TestAnUnreachablePollAfterANotifiedClockPairRestartsTheCountButTheProblemStaysNotified(t *testing.T) {
	clock := clockPoll(serverA, keyOne, 40)
	got := feed(clock, clock, unreachablePoll(serverA, keyOne), clock, clock)
	expect(t, "after a pair", got, nil, landline(clockAheadBody), nil, nil, nil)
}

func TestAChangedCredentialMakesANewProblemWhoseClockPairNotifiesAgain(t *testing.T) {
	got := feed(
		clockPoll(serverA, keyOne, 40), clockPoll(serverA, keyOne, 40),
		clockPoll(serverA, keyTwo, 40), clockPoll(serverA, keyTwo, 40),
	)
	expect(t, "new credential", got, nil, landline(clockAheadBody), nil, landline(clockAheadBody))
}

func TestTheRuleFollowsTheReasonAndNeverTheAdviceText(t *testing.T) {
	refusedWithClockText := refusedPoll(serverA, keyOne)
	refusedWithClockText.KeyRefusal = "the clock of this machine runs 40 seconds ahead of the server's. Set the clock"
	clockWithGenericText := clockPoll(serverA, keyOne, 40)
	clockWithGenericText.KeyRefusal = "the server refused this machine's key. The shared secret may have been rotated"
	expect(t, "refused", feed(refusedWithClockText, refusedWithClockText), landline(refusedBody), nil)
	expect(t, "clock", feed(clockWithGenericText, clockWithGenericText), nil, landline(clockAheadBody))
}

func TestPollingTheSameValueTwiceWithTheSameObservedGivesTheSameResultAndLeavesTheReceiverAlone(t *testing.T) {
	var notices Notices
	before := notices
	poll := clockPoll(serverA, keyOne, 40)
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
