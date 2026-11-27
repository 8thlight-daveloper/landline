//go:build contract_bridge_server

package server

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/8thlight-daveloper/landline/internal/model"
)

type deliveryParams struct {
	ID   string            `json:"id"`
	Text string            `json:"text"`
	Meta map[string]string `json:"meta"`
}

var errNoSuchDelivery = fmt.Errorf("reporting failed: %w", model.ErrDeliveryGone)

var errOtherFailure = errors.New("404 page not found")

var replyEnvelope = model.Envelope{ID: "m-9c2e", From: "b7c1", Thread: "main", Kind: model.KindReply, InReplyTo: "m-0001", Body: "Thanks, merging now."}

var replyText = model.Render(replyEnvelope, model.Agent{Harness: "claude-code", Host: "host-b"})

func (r *rig) reportFromPlugin(callID int, deliveryID string, params map[string]any) message {
	r.t.Helper()
	params["id"] = deliveryID
	return r.call(callID, "landline/report", params)
}

func TestADeliveryIsSentWholeWithItsMeta(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliverText("d-41", replyText, replyEnvelope, r.clock.Now())
	got := decode[deliveryParams](t, r.waitNotifications("landline/delivery", 1)[0].Params)
	if got.ID != "d-41" || got.Text != replyText {
		t.Fatalf("delivery %+v", got)
	}
	want := map[string]string{"from": "b7c1", "thread": "main", "kind": "reply", "id": "m-9c2e", "in_reply_to": "m-0001"}
	if !reflect.DeepEqual(got.Meta, want) {
		t.Fatalf("meta %v, want %v", got.Meta, want)
	}
}

func TestTheMetaLeavesOutAnEmptyInReplyTo(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	got := decode[deliveryParams](t, r.waitNotifications("landline/delivery", 1)[0].Params)
	if _, ok := got.Meta["in_reply_to"]; ok {
		t.Fatalf("meta %v", got.Meta)
	}
}

func TestAPluginReportIsPassedOnAndAnswered(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	m := r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})
	if m.Error != nil || !isEmptyObject(m.Result) {
		t.Fatalf("report answer %+v", m)
	}
	if got := r.waitReport("d-1", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{OK: true}}) {
		t.Fatalf("reports %+v", got)
	}
	r.deliver("d-2", r.clock.Now())
	r.waitNotifications("landline/delivery", 2)
	if m := r.reportFromPlugin(3, "d-2", map[string]any{"ok": false, "error": "the harness is closing"}); m.Error != nil || !isEmptyObject(m.Result) {
		t.Fatalf("report answer %+v", m)
	}
	if got := r.waitReport("d-2", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the harness is closing"}}) {
		t.Fatalf("reports %+v", got)
	}
}

func TestAReportWithOKAndAnErrorOrWithNeitherIsInvalidParams(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	if code := errorCode(t, r.reportFromPlugin(2, "d-1", map[string]any{"ok": true, "error": "both"})); code != -32602 {
		t.Fatalf("ok with an error: code %d", code)
	}
	if code := errorCode(t, r.reportFromPlugin(3, "d-1", map[string]any{"ok": false})); code != -32602 {
		t.Fatalf("not ok with no error: code %d", code)
	}
	if code := errorCode(t, r.reportFromPlugin(4, "d-1", map[string]any{"error": "no ok"})); code != -32602 {
		t.Fatalf("no ok: code %d", code)
	}
	if got := r.reports.of("d-1"); len(got) != 0 {
		t.Fatalf("an invalid report was passed on: %+v", got)
	}
}

func TestAReportForAnUnknownOrRepeatedDeliveryIsMinus32006(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	if code := errorCode(t, r.reportFromPlugin(2, "d-none", map[string]any{"ok": true})); code != -32006 {
		t.Fatalf("unknown: code %d", code)
	}
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.reportFromPlugin(3, "d-1", map[string]any{"ok": true})
	if code := errorCode(t, r.reportFromPlugin(4, "d-1", map[string]any{"ok": true})); code != -32006 {
		t.Fatalf("repeated: code %d", code)
	}
	if got := r.reports.of("d-1"); len(got) != 1 {
		t.Fatalf("reports passed on %+v", got)
	}
}

func TestATextWithoutTheMarkerIsNotSentAndIsReported(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	for id, text := range map[string]string{
		"d-plain":   "The build is green.",
		"d-late":    "hello\n[landline] " + model.Marker + "\n",
		"d-nobreak": "[landline] " + model.Marker,
	} {
		r.deliverText(id, text, model.Envelope{ID: "m-" + id, From: "b7c1", Thread: "main", Kind: model.KindChat}, r.clock.Now())
		if got := r.waitReport(id, 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the delivery text lacks the landline marker"}}) {
			t.Fatalf("%s: reports %+v", id, got)
		}
	}
	r.never("a text without the marker was sent", func() bool { return len(r.notifications("landline/delivery")) > 0 })
}

func TestACodexChallengeIsNotSentAndIsReported(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.bridge.Deliver(model.Delivery{ID: "d-c", Kind: model.DeliveryChallenge, Text: markedText, Target: "thread-1"}, r.clock.Now(), r.reports.For("d-c"))
	if got := r.waitReport("d-c", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "this session cannot run a Codex wake"}}) {
		t.Fatalf("reports %+v", got)
	}
	r.never("a challenge was sent", func() bool { return len(r.notifications("landline/delivery")) > 0 })
}

func TestDeliverReturnsAtOnceAndDeliveriesGoOneAtATimeInOrder(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	returned := make(chan struct{})
	go func() {
		r.deliver("d-1", r.clock.Now())
		r.deliver("d-2", r.clock.Now())
		r.deliver("d-3", r.clock.Now())
		close(returned)
	}()
	select {
	case <-returned:
	case <-waitTimer():
		t.Fatal("Deliver blocked while the plugin had not reported")
	}
	r.waitNotifications("landline/delivery", 1)
	r.never("a second delivery was sent before the first was reported", func() bool { return len(r.notifications("landline/delivery")) > 1 })
	r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})
	r.waitNotifications("landline/delivery", 2)
	r.reportFromPlugin(3, "d-2", map[string]any{"ok": true})
	sent := r.waitNotifications("landline/delivery", 3)
	ids := []string{}
	for _, each := range sent {
		ids = append(ids, decode[deliveryParams](t, each.Params).ID)
	}
	if !reflect.DeepEqual(ids, []string{"d-1", "d-2", "d-3"}) {
		t.Fatalf("order %v", ids)
	}
}

func TestADeliveryHeldPastItsLimitIsDroppedAsBusy(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(5 * time.Second)
	r.deliver("d-2", r.clock.Now())
	r.clock.Advance(10 * time.Second)
	r.waitReport("d-1", 1)
	r.clock.Advance(5*time.Second + time.Millisecond)
	if got := r.waitReport("d-2", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the session was busy with an earlier delivery"}}) {
		t.Fatalf("held delivery reports %+v", got)
	}
	r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})
	r.never("a delivery past its limit was sent", func() bool { return len(r.notifications("landline/delivery")) > 1 })
}

func TestTheLimitCountsFromTheReadTimeNotFromTheSend(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	readAt := r.clock.Now()
	r.clock.Advance(10 * time.Second)
	r.deliver("d-1", readAt)
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(5*time.Second + time.Millisecond)
	if got := r.waitReport("d-1", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the plugin did not report the delivery, and it may still arrive"}}) {
		t.Fatalf("reports %+v", got)
	}
}

func TestAnUnreportedDeliveryIsReportedAsMayStillArriveAtItsLimitAndNotBefore(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(limit - time.Millisecond)
	r.never("reported before the limit", func() bool { return len(r.reports.of("d-1")) > 0 })
	r.clock.Advance(time.Millisecond)
	if got := r.waitReport("d-1", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the plugin did not report the delivery, and it may still arrive"}}) {
		t.Fatalf("reports %+v", got)
	}
}

func TestALateReportGetsMinus32006IsNotPassedOnAndFreesTheNext(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(limit)
	r.waitReport("d-1", 1)
	r.deliver("d-2", r.clock.Now())
	r.never("the next delivery went out while the late one could still be with the harness", func() bool {
		return len(r.notifications("landline/delivery")) > 1
	})
	if code := errorCode(t, r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})); code != -32006 {
		t.Fatalf("late report: code %d", code)
	}
	if got := r.reports.of("d-1"); len(got) != 1 {
		t.Fatalf("the late report was passed on: %+v", got)
	}
	r.waitNotifications("landline/delivery", 2)
}

func TestAfterTwiceTheLimitTheBridgeGoesOnWithANotice(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(limit)
	r.waitReport("d-1", 1)
	r.clock.Advance(time.Second)
	r.deliver("d-2", r.clock.Now())
	r.clock.Advance(limit - time.Second - time.Millisecond)
	r.never("went on before twice the limit", func() bool { return len(r.notifications("landline/delivery")) > 1 })
	r.clock.Advance(time.Millisecond)
	r.waitNotifications("landline/delivery", 2)
	r.waitNotice("the plugin has not reported delivery d-1 for 30s")
}

func TestTheGiveUpNoticeNamesTwiceTheLimitInForce(t *testing.T) {
	r := newRig(t, setup{limit: 2 * time.Second})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(2 * time.Second)
	r.waitReport("d-1", 1)
	r.clock.Advance(2 * time.Second)
	r.waitNotice("the plugin has not reported delivery d-1 for 4s")
}

func TestWhenTheStreamEndsHeldDeliveriesAreFailedAndNeverSent(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.deliver("d-2", r.clock.Now())
	r.deliver("d-3", r.clock.Now())
	r.deliver("d-5", r.clock.Now())
	r.reports.mu.Lock()
	r.reports.fail["d-3"] = errNoSuchDelivery
	r.reports.fail["d-5"] = errOtherFailure
	r.reports.mu.Unlock()
	r.bridge.StreamEnded()
	for _, id := range []string{"d-2", "d-3", "d-5"} {
		if got := r.waitReport(id, 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the stream ended before delivery"}}) {
			t.Fatalf("%s reports %+v", id, got)
		}
	}
	if len(r.reports.of("d-1")) != 0 {
		t.Fatalf("the delivery with the plugin was failed by the stream end")
	}
	r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})
	if got := r.waitReport("d-1", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{OK: true}}) {
		t.Fatalf("d-1 reports %+v", got)
	}
	r.never("a held delivery was sent after the stream ended", func() bool { return len(r.notifications("landline/delivery")) > 1 })
	r.waitNotice("the switchboard refused the report for delivery d-5: 404 page not found")
	if strings.Contains(r.notices.String(), "d-3") {
		t.Fatalf("a report the switchboard no longer wanted was noticed: %q", r.notices.String())
	}
	r.deliver("d-4", r.clock.Now())
	sent := r.waitNotifications("landline/delivery", 2)
	if got := decode[deliveryParams](t, sent[1].Params).ID; got != "d-4" {
		t.Fatalf("after the stream ended, sent %s", got)
	}
	r.reportFromPlugin(3, "d-4", map[string]any{"ok": true})
	if got := r.waitReport("d-4", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{OK: true}}) {
		t.Fatalf("d-4 reports %+v", got)
	}
}

func TestARefusedReportForADeliveryWithThePluginGetsANotice(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.reports.mu.Lock()
	r.reports.fail["d-1"] = errNoSuchDelivery
	r.reports.mu.Unlock()
	r.bridge.StreamEnded()
	r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})
	r.waitReport("d-1", 1)
	r.waitNotice("the switchboard refused the report for delivery d-1: " + errNoSuchDelivery.Error())
}

func TestAtExitEveryHeldOrSentDeliveryIsReportedAsSessionEnded(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.deliver("d-2", r.clock.Now())
	r.in.Close()
	select {
	case <-r.done:
	case <-waitTimer():
		t.Fatal("serve did not return")
	}
	for _, id := range []string{"d-1", "d-2"} {
		if got := r.reports.of(id); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the session ended"}}) {
			t.Fatalf("%s reports %+v", id, got)
		}
	}
}

func TestAtExitADeliveryGivenUpOnOrFailedAtStreamEndKeepsItsOneReport(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.deliver("d-2", r.clock.Now())
	r.bridge.StreamEnded()
	r.waitReport("d-2", 1)
	r.clock.Advance(limit)
	r.waitReport("d-1", 1)
	r.in.Close()
	select {
	case <-r.done:
	case <-waitTimer():
		t.Fatal("serve did not return")
	}
	if got := r.reports.of("d-1"); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the plugin did not report the delivery, and it may still arrive"}}) {
		t.Fatalf("d-1 reports %+v", got)
	}
	if got := r.reports.of("d-2"); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the stream ended before delivery"}}) {
		t.Fatalf("d-2 reports %+v", got)
	}
}

func TestARefusedReportTheBridgeMakesItselfGetsANotice(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.reports.mu.Lock()
	r.reports.fail["d-1"] = errNoSuchDelivery
	r.reports.fail["d-2"] = errNoSuchDelivery
	r.reports.mu.Unlock()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.deliver("d-2", r.clock.Now())
	r.clock.Advance(limit)
	r.waitReport("d-1", 1)
	r.waitReport("d-2", 1)
	for _, id := range []string{"d-1", "d-2"} {
		r.waitNotice("the switchboard refused the report for delivery " + id + ": " + errNoSuchDelivery.Error())
	}
}

func TestAHeldDeliverysLimitCountsFromItsReadTimeNotFromDeliver(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	readEarlier := r.clock.Now()
	r.clock.Advance(10 * time.Second)
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.deliver("d-2", readEarlier)
	r.clock.Advance(5*time.Second + time.Millisecond)
	if got := r.waitReport("d-2", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the session was busy with an earlier delivery"}}) {
		t.Fatalf("d-2 reports %+v", got)
	}
	if got := r.reports.of("d-1"); len(got) != 0 {
		t.Fatalf("d-1 was reported early %+v", got)
	}
}

func TestADeliveryThatCannotBeSentIsReportedWithTodaysText(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	cases := []struct {
		delivery model.Delivery
		want     string
	}{
		{model.Delivery{ID: "d-empty", Kind: model.DeliveryMessage, Message: &model.WireEnvelope{ID: "m-1", From: "b7c1"}}, "the delivery has no text"},
		{model.Delivery{ID: "d-kind", Kind: model.DeliveryKind("wave"), Text: markedText}, "unknown delivery kind: wave"},
		{model.Delivery{ID: "d-nomessage", Kind: model.DeliveryMessage, Text: markedText}, "the message delivery has no message"},
	}
	for _, each := range cases {
		r.bridge.Deliver(each.delivery, r.clock.Now(), r.reports.For(each.delivery.ID))
		if got := r.waitReport(each.delivery.ID, 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: each.want}}) {
			t.Fatalf("%s reports %+v", each.delivery.ID, got)
		}
	}
	r.never("a delivery that cannot be sent was sent", func() bool { return len(r.notifications("landline/delivery")) > 0 })
}

func TestAZeroLimitMeansFifteenSeconds(t *testing.T) {
	r := newRig(t, setup{zeroLimit: true})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(15*time.Second - time.Millisecond)
	r.never("reported before 15 seconds", func() bool { return len(r.reports.of("d-1")) > 0 })
	r.clock.Advance(time.Millisecond)
	if got := r.waitReport("d-1", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the plugin did not report the delivery, and it may still arrive"}}) {
		t.Fatalf("reports %+v", got)
	}
}

func TestAReportHandledAfterTheDeadlineIsLateEvenBeforeTheTimerRuns(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.MoveWithoutFiring(limit)
	if code := errorCode(t, r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})); code != -32006 {
		t.Fatalf("a report past the deadline: code %d", code)
	}
	if got := r.waitReport("d-1", 1); !reflect.DeepEqual(got, []model.DeliveryReport{{Error: "the plugin did not report the delivery, and it may still arrive"}}) {
		t.Fatalf("reports %+v", got)
	}
	r.clock.Advance(0)
	r.never("a second report", func() bool { return len(r.reports.of("d-1")) > 1 })
}

func TestANoticeCleansControlCharactersFromTheErrorText(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.reports.mu.Lock()
	r.reports.fail["d-1"] = errors.New("refused\nfake line \x1b[31mred\x07")
	r.reports.mu.Unlock()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.reportFromPlugin(2, "d-1", map[string]any{"ok": true})
	r.waitNotice("the switchboard refused the report for delivery d-1: refused fake line  [31mred ")
	if lines := r.noticeLines(); len(lines) != 1 {
		t.Fatalf("the notice spans lines: %q", r.notices.String())
	}
}

func TestBothNoticesCleanTheDeliveryIDAndEveryKindOfCharacterInTheErrorText(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	dirtyID := "d-1\u2028\u2029\u200b\x1b\u0085\u009b\u200c"
	cleanID := "d-1      \u200c"
	r.reports.mu.Lock()
	r.reports.fail[dirtyID] = errors.New("refused\nline\u2028para\u2029zero\u200bright\u202eend\x07 isolate\u2066bom\ufeffjoiner\u2060 kept: a\u200cb\u200dc\u00add")
	r.reports.mu.Unlock()
	r.deliver(dirtyID, r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(limit)
	r.waitReport(dirtyID, 1)
	r.clock.Advance(limit)
	want := []string{
		"the switchboard refused the report for delivery " + cleanID + ": refused line para zero right end  isolate bom joiner  kept: a\u200cb\u200dc\u00add",
		"the plugin has not reported delivery " + cleanID + " for 30s",
	}
	r.eventually("both cleaned notices", func() bool { return len(r.noticeLines()) == 2 })
	if got := r.noticeLines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("notices %q, want %q", got, want)
	}
}

func TestTheStreamEndNoticeIsCleanedToo(t *testing.T) {
	r := newRig(t, setup{})
	r.hello()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	dirtyID := "d-2\u2028\u202e\x1b\u009b\u200c"
	r.reports.mu.Lock()
	r.reports.fail[dirtyID] = errors.New("refused\nline\u2066isolate\ufeffend\x07 kept: a\u200db")
	r.reports.mu.Unlock()
	r.deliver(dirtyID, r.clock.Now())
	r.bridge.StreamEnded()
	r.waitReport(dirtyID, 1)
	r.waitNotice("the switchboard refused the report for delivery d-2    \u200c: refused line isolate end  kept: a\u200db")
}

func TestANoticeReplacesEveryControlSeparatorAndFormatCharacterButTheThreeKept(t *testing.T) {
	kept := map[rune]bool{0x200c: true, 0x200d: true, 0xad: true}
	var dirty, clean strings.Builder
	dirty.WriteString("spaces\u00a0and\u3000stay ")
	clean.WriteString("spaces\u00a0and\u3000stay ")
	for _, table := range []*unicode.RangeTable{unicode.Cc, unicode.Zl, unicode.Zp, unicode.Cf} {
		for _, each := range everyRune(table) {
			dirty.WriteString("x" + string(each))
			if kept[each] {
				clean.WriteString("x" + string(each))
			} else {
				clean.WriteString("x ")
			}
		}
	}
	r := newRig(t, setup{})
	r.hello()
	r.reports.mu.Lock()
	r.reports.fail["d-1"] = errors.New(dirty.String())
	r.reports.mu.Unlock()
	r.deliver("d-1", r.clock.Now())
	r.waitNotifications("landline/delivery", 1)
	r.clock.Advance(limit)
	r.waitNotice("the switchboard refused the report for delivery d-1: " + clean.String())
}

func dirtyAndClean() (string, string) {
	var dirty, clean strings.Builder
	stays := "spaces\u00a0and\u3000private\ue000unassigned\u0378é😀 "
	dirty.WriteString(stays)
	clean.WriteString(stays)
	kept := map[rune]bool{0x200c: true, 0x200d: true, 0xad: true}
	for _, table := range []*unicode.RangeTable{unicode.Cc, unicode.Zl, unicode.Zp, unicode.Cf} {
		for _, each := range everyRune(table) {
			dirty.WriteString("x" + string(each))
			if kept[each] {
				clean.WriteString("x" + string(each))
			} else {
				clean.WriteString("x ")
			}
		}
	}
	return dirty.String(), clean.String()
}

func TestEveryNoticePathCleansTheIDAndTheErrorTheSameWay(t *testing.T) {
	dirty, clean := dirtyAndClean()
	dirtyID, cleanID := "d-"+dirty, "d-"+clean
	refused := "the switchboard refused the report for delivery " + cleanID + ": " + clean
	start := func(t *testing.T) *rig {
		r := newRig(t, setup{})
		r.hello()
		r.reports.mu.Lock()
		r.reports.fail[dirtyID] = errors.New(dirty)
		r.reports.mu.Unlock()
		return r
	}
	t.Run("the plugin's report", func(t *testing.T) {
		r := start(t)
		r.deliver(dirtyID, r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.reportFromPlugin(2, dirtyID, map[string]any{"ok": true})
		r.waitNotice(refused)
	})
	t.Run("the bridge's own report and the give-up", func(t *testing.T) {
		r := start(t)
		r.deliver(dirtyID, r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.clock.Advance(limit)
		r.waitNotice(refused)
		r.clock.Advance(limit)
		r.waitNotice("the plugin has not reported delivery " + cleanID + " for 30s")
	})
	t.Run("the stream end", func(t *testing.T) {
		r := start(t)
		r.deliver("d-1", r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.deliver(dirtyID, r.clock.Now())
		r.bridge.StreamEnded()
		r.waitNotice(refused)
	})
	t.Run("a delivery refused at Deliver", func(t *testing.T) {
		r := start(t)
		envelope := model.Envelope{ID: "m-1", From: "b7c1", Thread: "main", Kind: model.KindChat, Body: "no marker"}
		r.deliverText(dirtyID, "The build is green.", envelope, r.clock.Now())
		r.waitNotice(refused)
	})
	t.Run("a held delivery dropped as busy", func(t *testing.T) {
		r := start(t)
		r.deliver("d-1", r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.deliver(dirtyID, r.clock.Now())
		r.clock.Advance(limit)
		r.waitNotice(refused)
	})
	t.Run("a report handled past the deadline", func(t *testing.T) {
		r := start(t)
		r.deliver(dirtyID, r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.clock.MoveWithoutFiring(limit)
		r.reportFromPlugin(2, dirtyID, map[string]any{"ok": true})
		r.waitNotice(refused)
	})
	t.Run("a held delivery at the session ending", func(t *testing.T) {
		r := start(t)
		r.deliver("d-1", r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.deliver(dirtyID, r.clock.Now())
		r.in.Close()
		select {
		case <-r.done:
		case <-waitTimer():
			t.Fatal("serve did not return")
		}
		r.waitNotice(refused)
	})
	t.Run("the session ending", func(t *testing.T) {
		r := start(t)
		r.deliver(dirtyID, r.clock.Now())
		r.waitNotifications("landline/delivery", 1)
		r.in.Close()
		select {
		case <-r.done:
		case <-waitTimer():
			t.Fatal("serve did not return")
		}
		r.waitNotice(refused)
	})
}

func everyRune(table *unicode.RangeTable) []rune {
	var runes []rune
	for _, each := range table.R16 {
		for value := rune(each.Lo); value <= rune(each.Hi); value += rune(each.Stride) {
			runes = append(runes, value)
		}
	}
	for _, each := range table.R32 {
		for value := rune(each.Lo); value <= rune(each.Hi); value += rune(each.Stride) {
			runes = append(runes, value)
		}
	}
	return runes
}
