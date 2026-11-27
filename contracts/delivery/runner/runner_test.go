//go:build contract_delivery_runner

package runner

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/8thlight-daveloper/landline/internal/model"
)

const waitFor = 3 * time.Second

const quiet = 150 * time.Millisecond

var start = time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

type stream func(ctx context.Context, handle func(model.Delivery)) error

type reportCall struct {
	id     string
	report model.DeliveryReport
}

type fakeSwitchboard struct {
	mu        sync.Mutex
	streams   []stream
	opened    int
	reportErr error
	reports   []reportCall
	held      chan struct{}
}

func (f *fakeSwitchboard) Deliveries(ctx context.Context, handle func(model.Delivery)) error {
	f.mu.Lock()
	f.opened++
	var next stream
	if len(f.streams) > 0 {
		next, f.streams = f.streams[0], f.streams[1:]
	}
	f.mu.Unlock()
	if next == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return next(ctx, handle)
}

func (f *fakeSwitchboard) Report(id string, report model.DeliveryReport) error {
	f.mu.Lock()
	f.reports = append(f.reports, reportCall{id, report})
	err, held := f.reportErr, f.held
	f.mu.Unlock()
	if held != nil {
		<-held
	}
	return err
}

func (f *fakeSwitchboard) openedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened
}

func (f *fakeSwitchboard) reportCalls() []reportCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]reportCall(nil), f.reports...)
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(by)
}

func failing(text string) stream {
	return func(context.Context, func(model.Delivery)) error { return errors.New(text) }
}

func deliveringThen(err error, deliveries ...model.Delivery) stream {
	return func(_ context.Context, handle func(model.Delivery)) error {
		for _, each := range deliveries {
			handle(each)
		}
		return err
	}
}

func lasting(clock *fakeClock, by time.Duration, err error) stream {
	return func(context.Context, func(model.Delivery)) error {
		clock.advance(by)
		return err
	}
}

func message(id string) model.Delivery {
	envelope := model.WireEnvelope{ID: "m-" + id, From: "b7c1", Thread: "main", Kind: model.KindChat, Text: "hello"}
	return model.Delivery{ID: id, Kind: model.DeliveryMessage, Text: "hello", Message: &envelope}
}

func challenge(id string) model.Delivery {
	return model.Delivery{ID: id, Kind: model.DeliveryChallenge, Target: "thread-1", Text: "code 4821"}
}

type sleeps struct{ got chan time.Duration }

func newSleeps() *sleeps { return &sleeps{got: make(chan time.Duration, 64)} }

func (s *sleeps) sleep(d time.Duration) { s.got <- d }

func (s *sleeps) take(t *testing.T, count int) []time.Duration {
	t.Helper()
	var got []time.Duration
	for len(got) < count {
		select {
		case d := <-s.got:
			got = append(got, d)
		case <-time.After(waitFor):
			t.Fatalf("got sleeps %v, want %d", got, count)
		}
	}
	return got
}

type run struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func begin(t *testing.T, options Options) *run {
	t.Helper()
	return beginWith(t, context.Background(), options)
}

func beginWith(t *testing.T, parent context.Context, options Options) *run {
	t.Helper()
	ctx, cancel := context.WithCancel(parent)
	r := &run{cancel: cancel, done: make(chan struct{})}
	runner := newImpl(options)
	go func() {
		defer close(r.done)
		runner.Run(ctx)
	}()
	t.Cleanup(r.stop(t))
	return r
}

func (r *run) stop(t *testing.T) func() {
	return func() {
		r.cancel()
		select {
		case <-r.done:
		case <-time.After(waitFor):
			t.Error("Run did not return after its context ended")
		}
	}
}

type handled struct {
	delivery model.Delivery
	readAt   time.Time
	report   func(model.DeliveryReport) error
}

func recorder() (Handler, chan handled) {
	got := make(chan handled, 64)
	return func(delivery model.Delivery, readAt time.Time, report func(model.DeliveryReport) error) {
		got <- handled{delivery, readAt, report}
	}, got
}

func next(t *testing.T, got chan handled) handled {
	t.Helper()
	select {
	case h := <-got:
		return h
	case <-time.After(waitFor):
		t.Fatal("no delivery reached the handler")
	}
	return handled{}
}

func TestEachDeliveryReachesTheHandlerInOrderWithTheTimeItWasRead(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: start}
	switchboard := &fakeSwitchboard{streams: []stream{func(ctx context.Context, handle func(model.Delivery)) error {
		handle(message("d-1"))
		clock.advance(7 * time.Second)
		handle(challenge("d-2"))
		<-ctx.Done()
		return ctx.Err()
	}}}
	handle, got := recorder()
	begin(t, Options{Switchboard: switchboard, Handle: handle, Now: clock.Now, Sleep: func(time.Duration) {}})
	first, second := next(t, got), next(t, got)
	if first.delivery.ID != "d-1" || !first.readAt.Equal(start) {
		t.Fatalf("first %s at %v", first.delivery.ID, first.readAt)
	}
	if second.delivery.ID != "d-2" || !second.readAt.Equal(start.Add(7*time.Second)) {
		t.Fatalf("second %s at %v", second.delivery.ID, second.readAt)
	}
	if !reflect.DeepEqual(first.delivery, message("d-1")) || !reflect.DeepEqual(second.delivery, challenge("d-2")) {
		t.Fatalf("a delivery changed on the way: %+v %+v", first.delivery, second.delivery)
	}
}

func TestTheNextDeliveryIsNotReadUntilTheHandlerReturns(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var inHandler, returned atomic.Bool
	order := make(chan string, 4)
	switchboard := &fakeSwitchboard{streams: []stream{func(ctx context.Context, handle func(model.Delivery)) error {
		handle(message("d-1"))
		if !returned.Load() {
			order <- "the stream went on before the handler returned"
		}
		handle(message("d-2"))
		order <- "done"
		<-ctx.Done()
		return ctx.Err()
	}}}
	handle := func(delivery model.Delivery, _ time.Time, _ func(model.DeliveryReport) error) {
		if delivery.ID == "d-1" {
			inHandler.Store(true)
			<-release
			returned.Store(true)
		}
	}
	begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {}})
	deadline := time.Now().Add(waitFor)
	for !inHandler.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	select {
	case got := <-order:
		t.Fatalf("got %q while the handler still held d-1", got)
	case <-time.After(quiet):
	}
	close(release)
	select {
	case got := <-order:
		if got != "done" {
			t.Fatal(got)
		}
	case <-time.After(waitFor):
		t.Fatal("the stream did not go on after the handler returned")
	}
}

func TestReportSendsTheDeliveryIDAndTheReportAsGiven(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{streams: []stream{deliveringThen(nil, message("d-1"), message("d-2"))}}
	handle, got := recorder()
	begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {}})
	first, second := next(t, got), next(t, got)
	if err := second.report(model.DeliveryReport{Error: "busy"}); err != nil {
		t.Fatal(err)
	}
	if err := first.report(model.DeliveryReport{OK: true}); err != nil {
		t.Fatal(err)
	}
	calls := switchboard.reportCalls()
	want := []reportCall{{"d-2", model.DeliveryReport{Error: "busy"}}, {"d-1", model.DeliveryReport{OK: true}}}
	if len(calls) != 2 || calls[0] != want[0] || calls[1] != want[1] {
		t.Fatalf("reports %+v", calls)
	}
}

func TestADeliveryIsReportedOnceAndASecondReportIsAnErrorThatNeverReachesTheSwitchboard(t *testing.T) {
	t.Parallel()
	for _, firstFails := range []bool{false, true} {
		switchboard := &fakeSwitchboard{streams: []stream{deliveringThen(nil, message("d-1"))}}
		if firstFails {
			switchboard.reportErr = errors.New("connection refused")
		}
		handle, got := recorder()
		begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {}})
		h := next(t, got)
		h.report(model.DeliveryReport{OK: true})
		err := h.report(model.DeliveryReport{Error: "again"})
		if err == nil || errors.Is(err, model.ErrDeliveryGone) {
			t.Fatalf("first fails %v: a second report answered %v", firstFails, err)
		}
		if calls := switchboard.reportCalls(); len(calls) != 1 {
			t.Fatalf("first fails %v: the switchboard got %d reports", firstFails, len(calls))
		}
	}
}

func TestReportsCalledTogetherReachTheSwitchboardOnce(t *testing.T) {
	t.Parallel()
	held := make(chan struct{})
	switchboard := &fakeSwitchboard{streams: []stream{deliveringThen(nil, message("d-1"))}, held: held}
	handle, got := recorder()
	begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {}})
	h := next(t, got)
	var wait sync.WaitGroup
	var succeeded atomic.Int32
	for range 16 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if h.report(model.DeliveryReport{OK: true}) == nil {
				succeeded.Add(1)
			}
		}()
	}
	time.Sleep(quiet)
	close(held)
	wait.Wait()
	if calls := len(switchboard.reportCalls()); calls != 1 || succeeded.Load() != 1 {
		t.Fatalf("%d reports reached the switchboard and %d succeeded", calls, succeeded.Load())
	}
}

func TestAReportTheSwitchboardNoLongerWantsMatchesErrDeliveryGoneByGoneNotByText(t *testing.T) {
	t.Parallel()
	gone := errors.New("no such delivery")
	notGone := errors.New("404 page not found: the switchboard holds no delivery with that id")
	for _, c := range []struct {
		name     string
		refusal  error
		wantGone bool
	}{
		{"gone", gone, true},
		{"not gone, though its text says 404", notGone, false},
	} {
		switchboard := &fakeSwitchboard{streams: []stream{deliveringThen(nil, message("d-1"))}, reportErr: c.refusal}
		handle, got := recorder()
		begin(t, Options{
			Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {},
			Gone: func(err error) bool { return errors.Is(err, gone) },
		})
		report := next(t, got).report
		err := report(model.DeliveryReport{OK: true})
		if errors.Is(err, model.ErrDeliveryGone) != c.wantGone {
			t.Fatalf("%s: errors.Is(%v, ErrDeliveryGone) is %v", c.name, err, !c.wantGone)
		}
		if again := report(model.DeliveryReport{OK: true}); again == nil || errors.Is(again, model.ErrDeliveryGone) {
			t.Fatalf("%s: a second report answered %v", c.name, again)
		}
		if !errors.Is(err, c.refusal) || !strings.Contains(err.Error(), c.refusal.Error()) {
			t.Fatalf("%s: %v lost the switchboard's error", c.name, err)
		}
	}
}

func TestWithoutGoneNoReportErrorMatchesErrDeliveryGone(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"no such delivery", "404 page not found: the switchboard holds no delivery with that id"} {
		refusal := errors.New(text)
		switchboard := &fakeSwitchboard{streams: []stream{deliveringThen(nil, message("d-1"))}, reportErr: refusal}
		handle, got := recorder()
		begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {}})
		err := next(t, got).report(model.DeliveryReport{OK: true})
		if !errors.Is(err, refusal) || errors.Is(err, model.ErrDeliveryGone) {
			t.Fatalf("%q: got %v", text, err)
		}
	}
}

func TestAReportStillWorksAfterRunReturns(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{streams: []stream{deliveringThen(nil, message("d-1"))}}
	handle, got := recorder()
	r := begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: func(time.Duration) {}})
	h := next(t, got)
	r.stop(t)()
	if err := h.report(model.DeliveryReport{Error: "the session ended"}); err != nil {
		t.Fatal(err)
	}
	if calls := switchboard.reportCalls(); len(calls) != 1 || calls[0].report.Error != "the session ended" {
		t.Fatalf("reports %+v", calls)
	}
}

func TestAStreamErrorIsNotifiedAndRetriedWithDelaysDoublingFromOneSecondCappedAtThirty(t *testing.T) {
	t.Parallel()
	streams := make([]stream, 8)
	for i := range streams {
		streams[i] = failing("stream down")
	}
	switchboard := &fakeSwitchboard{streams: streams}
	slept := newSleeps()
	notes := make(chan string, 16)
	begin(t, Options{Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {}, Sleep: slept.sleep, Notify: func(s string) { notes <- s }})
	got := slept.take(t, 8)
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30, 30}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("delays %v", got)
		}
	}
	select {
	case note := <-notes:
		if note != "landline: the delivery stream failed: stream down" {
			t.Fatalf("notice %q", note)
		}
	case <-time.After(waitFor):
		t.Fatal("a stream error was not notified")
	}
}

func TestTheInjectedBackoffSeesAttemptsUpToFiveAndACleanEndIsNotNotified(t *testing.T) {
	t.Parallel()
	streams := make([]stream, 8)
	for i := range streams {
		streams[i] = deliveringThen(nil)
	}
	switchboard := &fakeSwitchboard{streams: streams}
	slept := newSleeps()
	notes := make(chan string, 16)
	begin(t, Options{
		Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {},
		Sleep: slept.sleep, Notify: func(s string) { notes <- s },
		Backoff: func(attempt int) time.Duration { return time.Duration(attempt+1) * time.Millisecond },
	})
	got := slept.take(t, 8)
	want := []time.Duration{1, 2, 3, 4, 5, 6, 6, 6}
	for i := range want {
		if got[i] != want[i]*time.Millisecond {
			t.Fatalf("delays %v", got)
		}
	}
	if len(notes) != 0 {
		t.Fatalf("a clean end was notified: %q", <-notes)
	}
}

func TestADeliveryResetsTheBackoff(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{streams: []stream{
		failing("a"), failing("b"), deliveringThen(errors.New("c"), message("d-1")), failing("d"),
	}}
	slept := newSleeps()
	begin(t, Options{Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {}, Sleep: slept.sleep})
	got := slept.take(t, 4)
	want := []time.Duration{1, 2, 1, 2}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("delays %v", got)
		}
	}
}

func TestAStreamThatLastedFiveSecondsByTheClockResetsTheBackoffAndOneThatDidNotDoesNot(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: start}
	switchboard := &fakeSwitchboard{streams: []stream{
		failing("a"), failing("b"),
		lasting(clock, 5*time.Second-time.Nanosecond, errors.New("c")),
		lasting(clock, 5*time.Second, errors.New("d")),
		failing("e"),
	}}
	slept := newSleeps()
	begin(t, Options{Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {}, Sleep: slept.sleep, Now: clock.Now})
	got := slept.take(t, 5)
	want := []time.Duration{1, 2, 4, 1, 2}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("delays %v", got)
		}
	}
}

func TestStreamEndedIsCalledEachTimeTheStreamEndsBeforeTheNoticeAndTheWait(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{streams: []stream{failing("a"), deliveringThen(nil)}}
	events := make(chan string, 16)
	begin(t, Options{
		Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {},
		Sleep:       func(time.Duration) { events <- "sleep" },
		Notify:      func(string) { events <- "notice" },
		StreamEnded: func() { events <- "ended" },
	})
	var got []string
	for len(got) < 5 {
		select {
		case e := <-events:
			got = append(got, e)
		case <-time.After(waitFor):
			t.Fatalf("events %v", got)
		}
	}
	if strings.Join(got, " ") != "ended notice sleep ended sleep" {
		t.Fatalf("events %v", got)
	}
}

func TestAnEndedContextStopsTheStreamWithNoNoticeNoStreamEndedAndNoReconnect(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{})
	switchboard := &fakeSwitchboard{streams: []stream{func(ctx context.Context, _ func(model.Delivery)) error {
		close(entered)
		<-ctx.Done()
		return errors.New("stream closed")
	}}}
	var notices, ended, slept atomic.Int32
	r := begin(t, Options{
		Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {},
		Sleep:       func(time.Duration) { slept.Add(1) },
		Notify:      func(string) { notices.Add(1) },
		StreamEnded: func() { ended.Add(1) },
	})
	<-entered
	r.stop(t)()
	if switchboard.openedCount() != 1 || notices.Load() != 0 || ended.Load() != 0 || slept.Load() != 0 {
		t.Fatalf("opened %d, notices %d, ended %d, sleeps %d", switchboard.openedCount(), notices.Load(), ended.Load(), slept.Load())
	}
}

func TestAContextEndedDuringTheWaitOpensNoNewStream(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{streams: []stream{failing("a")}}
	inSleep := make(chan struct{})
	release := make(chan struct{})
	r := begin(t, Options{
		Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {},
		Sleep: func(time.Duration) {
			close(inSleep)
			<-release
		},
	})
	<-inSleep
	r.cancel()
	close(release)
	select {
	case <-r.done:
	case <-time.After(waitFor):
		t.Fatal("Run did not return")
	}
	if switchboard.openedCount() != 1 {
		t.Fatalf("opened %d streams", switchboard.openedCount())
	}
}

func TestRunWithAnEndedContextOpensNoStream(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner := newImpl(Options{Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {}, Sleep: func(time.Duration) {}})
	done := make(chan struct{})
	go func() {
		runner.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(waitFor):
		t.Fatal("Run did not return")
	}
	if switchboard.openedCount() != 0 {
		t.Fatalf("opened %d streams", switchboard.openedCount())
	}
}

func TestTheStreamGetsTheRunContext(t *testing.T) {
	t.Parallel()
	type key struct{}
	seen := make(chan any, 1)
	switchboard := &fakeSwitchboard{streams: []stream{func(ctx context.Context, _ func(model.Delivery)) error {
		seen <- ctx.Value(key{})
		<-ctx.Done()
		return ctx.Err()
	}}}
	beginWith(t, context.WithValue(context.Background(), key{}, "run"), Options{Switchboard: switchboard, Handle: func(model.Delivery, time.Time, func(model.DeliveryReport) error) {}, Sleep: func(time.Duration) {}})
	select {
	case v := <-seen:
		if v != "run" {
			t.Fatalf("the stream got a context without the run's value: %v", v)
		}
	case <-time.After(waitFor):
		t.Fatal("no stream")
	}
}

func TestOptionalHooksMayBeLeftOut(t *testing.T) {
	t.Parallel()
	switchboard := &fakeSwitchboard{streams: []stream{failing("a"), deliveringThen(nil, message("d-1"))}, reportErr: errors.New("no such delivery")}
	handle, got := recorder()
	slept := newSleeps()
	begin(t, Options{Switchboard: switchboard, Handle: handle, Sleep: slept.sleep})
	slept.take(t, 1)
	h := next(t, got)
	if h.readAt.IsZero() || time.Since(h.readAt) > time.Minute || time.Until(h.readAt) > time.Minute {
		t.Fatalf("without Now the read time is %v", h.readAt)
	}
	if err := h.report(model.DeliveryReport{OK: true}); errors.Is(err, model.ErrDeliveryGone) || err == nil {
		t.Fatalf("got %v", err)
	}
}
