package acceptance

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (w *world) reportFailure(stream *rawStream, owner, errorText string) {
	w.t.Helper()
	d := stream.next(w.t)
	if status, body := w.post("/v1/deliveries/"+d.ID+"/report", w.token(owner), map[string]any{"ok": false, "error": errorText}); status != 200 {
		w.t.Fatalf("the failure report: %d %s", status, body)
	}
}

func (w *world) sendInBackground(from, to, body string) <-chan sendAnswer {
	answered := make(chan sendAnswer, 1)
	token := w.token(from)
	go func() { answered <- w.trySend(token, to, body) }()
	return answered
}

func answerOf(t *testing.T, answered <-chan sendAnswer) sendAnswer {
	t.Helper()
	select {
	case got := <-answered:
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("the send did not answer")
	}
	return sendAnswer{}
}

func TestAFailureReportedForARecipientAnswers502WithTheRecipientIDBeforeTheReasonAndTheLogHoldsTheSameText(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha", "bravo")
	stream := w.openStream("bravo", false)
	w.waitState("bravo", "connected")

	answered := w.sendInBackground("alpha", "bravo", "this one fails")
	w.reportFailure(stream, "bravo", "the channel write failed")

	got := answerOf(t, answered)
	want := "bravo could not take the message: the channel write failed"
	if got.status != 502 || unknownRecipientText(t, got.body) != want {
		t.Fatalf("got %d %s, want %q", got.status, got.body, want)
	}
	eventually(t, "the log result", func() bool { return logResults(w.logText())["this one fails"] == want })
	if !strings.Contains(w.hubErr.String(), want) {
		t.Fatalf("the switchboard did not print the failure:\n%s", w.hubErr.String())
	}
}

func TestAnEmptyReasonInAFailureReportBecomesItGaveNoReasonSoTheTextNeverEndsInAColon(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha", "bravo")
	stream := w.openStream("bravo", false)
	w.waitState("bravo", "connected")

	answered := w.sendInBackground("alpha", "bravo", "no reason given")
	w.reportFailure(stream, "bravo", "")

	got := answerOf(t, answered)
	want := "bravo could not take the message: it gave no reason"
	if got.status != 502 || unknownRecipientText(t, got.body) != want {
		t.Fatalf("got %d %s, want %q", got.status, got.body, want)
	}
	eventually(t, "the log result", func() bool { return logResults(w.logText())["no reason given"] == want })
}

func TestTheCapAndTheCleaningApplyToTheReasonAloneAndThePrefixIsAddedAfterThem(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha", "bravo")
	stream := w.openStream("bravo", false)
	w.waitState("bravo", "connected")

	answered := w.sendInBackground("alpha", "bravo", "a long reason")
	w.reportFailure(stream, "bravo", strings.Repeat("x", 300))
	got := answerOf(t, answered)
	want := "bravo could not take the message: " + strings.Repeat("x", 256)
	if got.status != 502 || unknownRecipientText(t, got.body) != want {
		t.Fatalf("a long reason: %d %s", got.status, got.body)
	}

	answered = w.sendInBackground("alpha", "bravo", "a reason with a line break")
	w.reportFailure(stream, "bravo", "first\nsecond")
	got = answerOf(t, answered)
	if want := "bravo could not take the message: first second"; got.status != 502 || unknownRecipientText(t, got.body) != want {
		t.Fatalf("a reason with a line break: %d %s, want %q", got.status, got.body, want)
	}
}

func TestAWaitThatEndsAnswers504NamingTheRecipientAndTheWaitAsAGoDurationAndTheLogHoldsTheSameText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ timeout, printed string }{{"500ms", "500ms"}, {"1500ms", "1.5s"}} {
		t.Run(c.timeout, func(t *testing.T) {
			t.Parallel()
			w := startHub(t, build(t), t.TempDir(), "", "--delivery-timeout", c.timeout)
			w.register("alpha", "bravo")
			w.openStream("bravo", false)
			w.waitState("bravo", "connected")

			status, body := w.sendHTTP("alpha", "bravo", "nobody reports this")

			want := "bravo sent no delivery report within " + c.printed + ". The message is in the log"
			if status != 504 || unknownRecipientText(t, body) != want {
				t.Fatalf("got %d %s, want %q", status, body, want)
			}
			eventually(t, "the log result", func() bool { return logResults(w.logText())["nobody reports this"] == want })
			if !strings.Contains(w.hubErr.String(), want) {
				t.Fatalf("the switchboard did not print the failure:\n%s", w.hubErr.String())
			}
		})
	}
}

func TestASenderThatGivesUpFirstLeavesTheNoReportBeforeTheRequestEndedTextInTheLog(t *testing.T) {
	t.Parallel()
	w := startHub(t, build(t), t.TempDir(), "", "--delivery-timeout", "20s")
	w.register("alpha", "bravo")
	stream := w.openStream("bravo", false)
	w.waitState("bravo", "connected")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "POST", w.url+"/v1/send", strings.NewReader(`{"to":"bravo","body":"the sender leaves"}`))
	request.Header.Set("Authorization", "Bearer "+w.token("alpha"))
	request.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(request); err == nil {
		resp.Body.Close()
		t.Fatalf("the send answered %d before the sender gave up", resp.StatusCode)
	}
	stream.next(t)

	want := "bravo sent no delivery report before the request ended. The message is in the log"
	eventually(t, "the log result", func() bool { return logResults(w.logText())["the sender leaves"] == want })
	eventually(t, "the switchboard notice", func() bool { return strings.Contains(w.hubErr.String(), want) })
}

func TestEachMCPClientWithNoWayToReceiveGetsItsOwnReasonBehindTheRecipientID(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	_, codexID := w.selfRegistered("tutor", "codex-mcp-client")
	_, otherID := w.selfRegistered("scout", "cursor")
	_, claudeID := w.selfRegistered("pilot", "claude-code")
	w.register("nameless")
	namelessID := "nameless"
	nameless := w.startMCP(t.TempDir(), "--as", namelessID)
	nameless.request("initialize", `{"protocolVersion":"2025-11-25"}`)
	nameless.stdin.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	nameless.request("tools/list", `{}`)
	w.waitState(namelessID, "connected")

	for name, c := range map[string]struct{ id, reason string }{
		"codex-mcp-client with no thread": {codexID, codexNoThread},
		"claude-code with no channel":     {claudeID, claudeNoChannel},
		"any other client name":           {otherID, otherNoReceive},
		"no client name":                  {namelessID, otherNoReceive},
	} {
		status, body := w.sendHTTP("alpha", c.id, "can you take this")
		if want := couldNotTake(c.id, c.reason); status != 502 || unknownRecipientText(t, body) != want {
			t.Errorf("%s: %d %s, want %q", name, status, body, want)
		}
	}
}

func TestTheLogResultOfARefusedSendIsTheTextTheSenderSawForEachClient(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	_, codexID := w.selfRegistered("tutor", "codex-mcp-client")

	status, body := w.sendHTTP("alpha", codexID, "to a codex session")

	want := couldNotTake(codexID, codexNoThread)
	if status != 502 || unknownRecipientText(t, body) != want {
		t.Fatalf("%d %s", status, body)
	}
	eventually(t, "the log result", func() bool { return logResults(w.logText())["to a codex session"] == want })
	if !strings.Contains(w.hubErr.String(), want) {
		t.Fatalf("the switchboard did not print the failure:\n%s", w.hubErr.String())
	}
}

func TestTheStatusesOfARequestRefusedBeforeAnyDeliveryKeepTheirTexts(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	w.channelAgent("bravo")
	for name, c := range map[string]struct {
		to, body string
		status   int
		text     string
	}{
		"unknown recipient": {"ghost", "hi", 404, "the recipient is not a registered agent"},
		"oversized":         {"bravo", strings.Repeat("x", 70*1024), 413, "the body is larger than 64 KiB"},
		"self":              {"alpha", "hi", 422, "an agent cannot send a message to itself"},
		"empty":             {"bravo", "   ", 422, "a message needs a body"},
	} {
		status, body := w.sendHTTP("alpha", c.to, c.body)
		if status != c.status || unknownRecipientText(t, body) != c.text {
			t.Errorf("%s: %d %s, want %d %q", name, status, body, c.status, c.text)
		}
	}
}

func TestACodexChallengeThatFailsAnswersWithTheCallersOwnIDAndNeverSaysTheMessageIsInTheLog(t *testing.T) {
	t.Parallel()
	w := startHub(t, build(t), t.TempDir(), "", "--delivery-timeout", "500ms")
	w.register("alpha")
	stream := w.openStream("alpha", false)
	w.waitState("alpha", "connected")
	attach := func() (int, string) {
		return w.post("/v1/attach", w.token("alpha"), map[string]string{"codex_thread": threadOne})
	}

	failed := make(chan [2]any, 1)
	go func() { status, body := attach(); failed <- [2]any{status, body} }()
	w.reportFailure(stream, "alpha", "codex queue: exit status 1")
	got := <-failed
	if want := "alpha could not take the challenge: codex queue: exit status 1"; got[0] != 502 || unknownRecipientText(t, got[1].(string)) != want {
		t.Errorf("a failed challenge: %v, want 502 %q", got, want)
	}

	status, body := attach()
	if want := "alpha sent no delivery report within 500ms"; status != 504 || unknownRecipientText(t, body) != want {
		t.Errorf("a challenge with no report: %d %s, want 504 %q", status, body, want)
	}
	if got := w.logText(); strings.TrimSpace(got) != "" {
		t.Errorf("a challenge reached the log: %q", got)
	}
	if !strings.Contains(w.hubErr.String(), "attach code for alpha could not be delivered: alpha could not take the challenge: codex queue: exit status 1") {
		t.Errorf("the switchboard notice lacks the same text:\n%s", w.hubErr.String())
	}
}

func TestACodexChallengeWhoseCallerGivesUpFirstIsNoticedWithoutTheLogSentence(t *testing.T) {
	t.Parallel()
	w := startHub(t, build(t), t.TempDir(), "", "--delivery-timeout", "20s")
	w.register("alpha")
	w.openStream("alpha", false)
	w.waitState("alpha", "connected")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "POST", w.url+"/v1/attach", strings.NewReader(`{"codex_thread":"`+threadOne+`"}`))
	request.Header.Set("Authorization", "Bearer "+w.token("alpha"))
	request.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(request); err == nil {
		resp.Body.Close()
		t.Fatalf("the attach answered %d before the caller gave up", resp.StatusCode)
	}

	want := "attach code for alpha could not be delivered: alpha sent no delivery report before the request ended"
	eventually(t, "the switchboard notice", func() bool { return strings.Contains(w.hubErr.String(), want) })
	if strings.Contains(w.hubErr.String(), "alpha sent no delivery report before the request ended"+logSentence) {
		t.Errorf("the notice for a challenge says the message is in the log:\n%s", w.hubErr.String())
	}
}

func TestAnOpencodeSessionAnswersACodexChallengeWithItCannotRunACodexWake(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startOpencodeMCP()
	p.toolFor("ses_A1", "landline_register", `{"model":"example-model"}`)
	id := w.agentForSession("ses_A1")["id"].(string)
	w.waitState(id, "connected")

	status, body := w.post("/v1/attach", w.token(id), map[string]string{"codex_thread": threadOne})

	if want := id + " could not take the challenge: it cannot run a Codex wake"; status != 502 || unknownRecipientText(t, body) != want {
		t.Fatalf("got %d %s, want %q", status, body, want)
	}
}

func TestABridgeSessionAnswersACodexChallengeWithItCannotRunACodexWake(t *testing.T) {
	t.Parallel()
	w := start(t)
	p := w.startBridge(t.TempDir())
	id := p.hello("s-7f3a", t.TempDir())
	w.waitState(id, "connected")

	status, body := w.post("/v1/attach", w.token(id), map[string]string{"codex_thread": threadOne})

	if want := id + " could not take the challenge: it cannot run a Codex wake"; status != 502 || unknownRecipientText(t, body) != want {
		t.Fatalf("got %d %s, want %q", status, body, want)
	}
}

func TestASendToAnOpencodeSessionThatHoldsNoSessionAnymoreNamesTheSessionAgent(t *testing.T) {
	t.Parallel()
	w := start(t)
	w.register("alpha")
	p := w.startOpencodeMCP()
	p.toolFor("ses_A1", "landline_register", `{"model":"example-model"}`)
	id := w.agentForSession("ses_A1")["id"].(string)
	w.waitState(id, "connected")
	if err := os.WriteFile(filepath.Join(w.config, "opencode-forgot"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	got := w.trySend(w.token("alpha"), id, "hello")

	if got.status != 502 || !strings.HasPrefix(unknownRecipientText(t, got.body), couldNotTake(id, "")) {
		t.Fatalf("send to a forgotten session: %+v", got)
	}
}
