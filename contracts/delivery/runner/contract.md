# delivery/runner

Status: draft, awaiting approval. Component: `delivery/runner`. Issue: none yet.

The delivery core of `landline-mcp`
([0250](../../../docs/decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md)). It holds the
switchboard's delivery stream, opens it again with backoff when it ends, and hands each delivery, with the time it read
it, to a handler that the front end gives it. The handler gets a function that reports that delivery to the switchboard
once. It is a driver: it calls the switchboard it is given and the functions in its options, and reads and writes
nothing else. It does not check the marker, keep a limit, wake Codex, or write to the harness. The front ends,
`mcp/server` and `bridge/server`, do.

The loop moves here from `mcp/server`, and its behavior does not change: the delays, the reset after a delivery or a
healthy stream, the stream-failure notice, and the stop when the process ends are what `mcp/server` does today.

The contract tests carry the build tag `contract_delivery_runner` until the component exists, so that `go test ./...`
builds without it. The builder removes the tag from the two test files.

## Interface

`api.go` defines `Switchboard`, `Handler`, `Options`, and `Runner`. The wiring test builds a runner with
`New(impl.Options{...})`, whose fields match `Options` one for one.

- `Switchboard` is the switchboard session. `Deliveries(ctx, handle)` opens the stream, calls `handle` once for each
  delivery it reads, in order, and returns when the stream ends or `ctx` ends. `Report(id, report)` posts one report.
- `Handle` is the front end's handler. It gets the delivery as read, the time the runner read it, and a report function.
- `Gone` tells whether a report error means the switchboard no longer holds the delivery. The entry point wires it to
  the client's status code, `404`, and never to the error's text, as principle C1 asks. It may be nil.
- `Backoff`, `Sleep`, and `Now` give the delay for an attempt, the wait, and the time. When nil they are the default
  backoff below, `time.Sleep`, and `time.Now`.
- `Notify` shows a notice to a person. It may be nil. The function given cleans the text, as principle C2 asks, so the
  runner passes the error text as it came.
- `StreamEnded` tells the front end that the stream ended. It may be nil.
- `Run(ctx)` runs the loop until `ctx` ends, and then returns.

## Rules

**Handing over.** Each delivery the stream reads goes to `Handle`, in the order read, with the value of `Now` at the
moment the runner read it, and with the delivery unchanged. The runner calls `Handle` from inside the stream's `handle`
callback, so the stream reads the next delivery only after `Handle` returns. The MCP front end delivers before it
returns, and the bridge queues and returns at once.

**Reporting.** The report function posts its report to `Switchboard.Report` with the delivery's id, as given. It may be
called from any goroutine, at any later time, including after `Run` returned.

- The first call reaches the switchboard. Every later call returns an error at once and never reaches the switchboard,
  whether the first call succeeded or failed. Calls made at the same time reach the switchboard once between them.
- When the switchboard's error makes `Gone` return true, the returned error matches `model.ErrDeliveryGone` under
  `errors.Is`, still matches the switchboard's error, and its text holds the switchboard's text. Otherwise the
  switchboard's error comes back and does not match `model.ErrDeliveryGone`. A later call's error never matches it.
- The runner does not notify a report error. The front end decides what a person sees.

**The stream ends.** When `Deliveries` returns and `ctx` has not ended, the runner, in order:

1. calls `StreamEnded`;
1. notifies `landline: the delivery stream failed: <error>` when the stream returned an error, and nothing when it
   returned nil;
1. waits `Backoff(attempt)` through `Sleep`;
1. opens the stream again, unless `ctx` ended during the wait.

**Backoff.** The attempt starts at 0. After each wait it grows by one, up to 5, and stays at 5. Before the wait it goes
back to 0 when the stream that just ended handed over at least one delivery, or stayed open 5 seconds or more by `Now`.
The default backoff is `2^attempt` seconds, at most 30 seconds, so the delays run 1, 2, 4, 8, 16, 30, 30 seconds.

**Stopping.** `Deliveries` gets `ctx`. When `ctx` ends, `Run` returns once `Deliveries` returns, with no `StreamEnded`,
no notice, no wait, and no new stream. `Run` with a `ctx` that already ended opens no stream. A wait already under way
finishes, and no stream opens after it.

## Side effects and data access

- Side effects: calls `Switchboard.Deliveries` and `Switchboard.Report`, and the functions in `Options`.
- Data access: reads a delivery's `ID`. It creates no model values, except the error that wraps `model.ErrDeliveryGone`.

## Decisions to know

| Decision                                                                                                  | Reversal |
| --------------------------------------------------------------------------------------------------------- | -------- |
| The runner knows a gone delivery through `Gone`, which the entry point wires to the status code           | cheap    |
| A report function reports once, and a later call fails without reaching the switchboard                   | cheap    |
| `StreamEnded` comes before the notice and the wait, so a front end can fail held deliveries without delay | cheap    |
| The notice text and the delays are the ones `mcp/server` uses today, which 0250 keeps                     | cheap    |
| A wait that is under way when `ctx` ends finishes. `Sleep` takes no context, as today                     | cheap    |
| The tests stay behind a build tag until the component exists                                              | cheap    |

## Properties

- **Reported once.** Each report function reaches the switchboard at most once.
- **One at a time.** The stream does not read the next delivery while `Handle` runs.
- **Bounded waits.** No default wait is longer than 30 seconds.

## Not covered

- What a front end does with a delivery or a report error. The front ends' contracts cover it. Today `mcp/server`
  notifies `landline: reporting delivery <id> failed: <error>` itself, and its handler keeps that notice.
- How the session opens the stream, signs, or registers again after a `401`. The session's own rules cover it.
- `Sleep` left nil. A test would wait a real second. It is `time.Sleep`, as today.

## Wrong implementations tried

| Wrong implementation                                                    | Caught by                                                                            |
| ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Run the handler in its own goroutine                                    | `TestTheNextDeliveryIsNotReadUntilTheHandlerReturns`                                 |
| Give the time the stream opened as the read time                        | `TestEachDeliveryReachesTheHandlerInOrderWithTheTimeItWasRead`                       |
| Drop a challenge's `Target` before the handler                          | `TestEachDeliveryReachesTheHandlerInOrderWithTheTimeItWasRead`                       |
| Let a report reach the switchboard more than once                       | `TestADeliveryIsReportedOnceAndASecondReportIsAnErrorThatNeverReachesTheSwitchboard` |
| Check that a report was used, then mark it after the call               | `TestReportsCalledTogetherReachTheSwitchboardOnce`                                   |
| Mark a report used only when it succeeded                               | `TestADeliveryIsReportedOnceAndASecondReportIsAnErrorThatNeverReachesTheSwitchboard` |
| Know a gone delivery by `404` in the error's text                       | `TestAReportTheSwitchboardNoLongerWantsMatchesErrDeliveryGoneByGoneNotByText`        |
| Return `model.ErrDeliveryGone` alone, or keep only the switchboard text | `TestAReportTheSwitchboardNoLongerWantsMatchesErrDeliveryGoneByGoneNotByText`        |
| Treat every report error as gone when `Gone` is nil                     | `TestWithoutGoneNoReportErrorMatchesErrDeliveryGone`                                 |
| Know a gone delivery by `404` in the error's text when `Gone` is nil    | `TestWithoutGoneNoReportErrorMatchesErrDeliveryGone`                                 |
| Let a later call return the first call's gone error                     | `TestAReportTheSwitchboardNoLongerWantsMatchesErrDeliveryGoneByGoneNotByText`        |
| Post a report other than the one given                                  | `TestReportSendsTheDeliveryIDAndTheReportAsGiven`                                    |
| Refuse a report after `Run` returned                                    | `TestAReportStillWorksAfterRunReturns`                                               |
| Notify nothing when the stream fails                                    | `TestAStreamErrorIsNotifiedAndRetriedWithDelaysDoublingFromOneSecondCappedAtThirty`  |
| Notify a stream that ended with nil                                     | `TestTheInjectedBackoffSeesAttemptsUpToFiveAndACleanEndIsNotNotified`                |
| Drop `landline: ` from the notice                                       | `TestAStreamErrorIsNotifiedAndRetriedWithDelaysDoublingFromOneSecondCappedAtThirty`  |
| Keep the backoff after a delivery                                       | `TestADeliveryResetsTheBackoff`                                                      |
| Keep the backoff after a stream that stayed open 5 seconds              | `TestAStreamThatLastedFiveSecondsByTheClockResetsTheBackoffAndOneThatDidNotDoesNot`  |
| Reset only after more than 5 seconds, or a little before 5 seconds      | `TestAStreamThatLastedFiveSecondsByTheClockResetsTheBackoffAndOneThatDidNotDoesNot`  |
| Measure the stream by the wall clock and not `Now`                      | `TestAStreamThatLastedFiveSecondsByTheClockResetsTheBackoffAndOneThatDidNotDoesNot`  |
| Let the attempt grow past 5                                             | `TestTheInjectedBackoffSeesAttemptsUpToFiveAndACleanEndIsNotNotified`                |
| Cap the default at 60 seconds, or start it at half a second             | `TestAStreamErrorIsNotifiedAndRetriedWithDelaysDoublingFromOneSecondCappedAtThirty`  |
| Never call `StreamEnded`, or call it after the wait                     | `TestStreamEndedIsCalledEachTimeTheStreamEndsBeforeTheNoticeAndTheWait`              |
| Notify before calling `StreamEnded`                                     | `TestStreamEndedIsCalledEachTimeTheStreamEndsBeforeTheNoticeAndTheWait`              |
| Call `StreamEnded`, notify, or wait after `ctx` ended                   | `TestAnEndedContextStopsTheStreamWithNoNoticeNoStreamEndedAndNoReconnect`            |
| Open a stream after a wait during which `ctx` ended                     | `TestAContextEndedDuringTheWaitOpensNoNewStream`                                     |
| Open a stream when `ctx` already ended                                  | `TestRunWithAnEndedContextOpensNoStream`                                             |
| Give the stream a context that `Run`'s context does not end             | `TestTheStreamGetsTheRunContext`                                                     |
| Default `Now` to the zero time                                          | `TestOptionalHooksMayBeLeftOut`                                                      |

Each row was run on 2026-11-27 against a reference build kept outside the repository, changed in the one way the row
names, and the named test failed under the race detector. The unchanged build passed the whole suite three times under
the race detector. Checks that something does not happen wait 150 milliseconds. The concurrent report test holds the
first report at the switchboard for that long, so a build that checks and marks apart lets a second call through.

## Fixture sources

- The delays 1, 2, 4, 8, 16, and 30 seconds, the cap of 5 attempts, the 5 second healthy stream, the reset after a
  delivery, and the notice `landline: the delivery stream failed: <error>` are what `mcp/server` does today, in its
  tests `TestAStreamErrorIsNotifiedAndRetriedWithDoublingDelaysCappedAtThirtySeconds`, `TestADeliveryResetsTheBackoff`,
  and `TestACleanReturnAlsoReconnectsAndUsesTheInjectedBackoff`, which
  [0250](../../../docs/decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md) keeps.
- `b7c1`, `main`, and the start time 2026-11-24 12:00 UTC are from the `bridge/server` contract's fixtures.
- Invented values of the documented shape: the delivery ids `d-1` and `d-2`, the target `thread-1`, the challenge text
  `code 4821`, the message ids `m-d-1` and `m-d-2`, the text `hello`, the report error `busy`, and the error texts
  `stream down`, `no such delivery`, `connection refused`, and
  `404 page not found: the switchboard holds no delivery with that id`.
