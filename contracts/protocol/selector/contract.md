# protocol/selector

Component: `protocol/selector`. Issue: none yet.

The protocol choice of `landline-mcp`
([0260](../../../docs/decisions/0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md), "The first
request picks the protocol"). It reads standard input up to the first request whose method is not `ping`, answers what
comes before it as the MCP front end answers it today, and hands the rest of the process to `mcp/server` or
`bridge/server`. It is a driver: it reads the input and writes the output it is given, and calls the two front ends. It
reads no file, starts nothing, and knows neither protocol beyond the lines this contract names. The entry point,
`cmd/landline-mcp`, builds both front ends and wires them in
([0250](../../../docs/decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md), "One delivery core,
two front ends").

The contract tests carry the build tag `contract_protocol_selector` until the component exists, so that `go test ./...`
builds without it. The builder removes the tag from the two test files.

## Interface

`api.go` defines `FrontEnd`, `Options`, and `Selector`. The wiring test builds a selector with
`New(impl.Options{MCP: ..., Bridge: ...})`.

- `FrontEnd` is a function `func(in io.Reader, out io.Writer) error` that serves one protocol until `in` closes. The
  entry point wraps `mcp/server` and `bridge/server` as one each.
- `Serve(in, out)` reads `in`, writes its own answers to `out`, and calls at most one front end with a reader and `out`.

## Rules

**Reading.** The selector reads `in` one line at a time, up to and including a newline or the end of the input. It trims
white space from both ends of each line, as Go's `bytes.TrimSpace` does, Unicode white space included, as the MCP front
end does today. A line that is empty after trimming is skipped: it gets no answer and does not reach a front end. A last
line with no newline is read like any other, also when it arrives with a read error.

A line is read as one JSON value, as Go's `json.Unmarshal` reads it today, so the order of its keys, the spaces between
them, escapes in its strings, and the case of the keys `id` and `method` do not change what it says. Anything after the
value other than white space makes the line not JSON. When a key appears twice, the last one wins. A non-string `method`
makes the line not JSON whatever its `id` is. A line has no length limit. The checks below run in the order of the
table, and the first that applies decides.

**Lines before the choice.** Each line that is not empty, in order:

| Line                                                                                | Answer                                                  | Reaches a front end                |
| ----------------------------------------------------------------------------------- | ------------------------------------------------------- | ---------------------------------- |
| Starts with `[` after trimming                                                      | `-32600`, `batch requests are not supported`, `null` id | no                                 |
| Not JSON, a JSON value that is neither an object nor `null`, or a non-string method | `-32700`, `parse error`, `null` id                      | no                                 |
| `null`, or a JSON object with no `id` key (a notification)                          | none                                                    | MCP only, before the choosing line |
| An `id` that is not a string or a number, `null` included                           | `-32600`, `id must be a string or a number`, `null` id  | no                                 |
| No `method`, an empty one, or `null`                                                | `-32600`, `method is required`, the request's `id`      | no                                 |
| `method` is exactly `ping`                                                          | `{}` as `result`, the request's `id`                    | no                                 |
| `method` starts with `landline/`                                                    | none. It picks the bridge                               | the bridge, as its first line      |
| Any other `method`                                                                  | none. It picks MCP                                      | MCP, as the choosing line          |

These are the answers the MCP front end gives today, in its tests and in `handleLine` of `internal/mcp/server`, which
decodes a line into a request with a raw `id` and a string `method`. A notification picks nothing, whatever its method,
including `landline/report` and `ping`. The prefix is exact and case matters: `landline`, `Landline/hello`, and
`landlinex/hello` pick MCP, and so do `Ping` and `PING`. An answer's `id` is the request's `id` exactly as sent, so
`123456789012345678901` and `1.0` come back as written. An id is a number only when Go can read it as a `float64`, as
MCP checks it today, so `1e999` is refused. A ping with a bad id gets the bad id answer, not `{}`.

Each answer is one JSON object on one line, ending in a newline, with `"jsonrpc": "2.0"`, an `id`, and exactly one of
`result` and `error`. An `error` has `code` and `message`. The selector writes each answer to `out` as soon as it reads
the line, before it reads the next one, so a ping is answered while the input stays open.

**The choice.** The first line that picks a front end ends the selector's reading. It calls that front end once, with
`out` and a reader that yields, in this order:

1. for MCP only, each notification read before the choice, trimmed, each followed by one newline, in the order read, so
   MCP still sees `notifications/initialized`. The bridge gets none, because its contract says its input starts with the
   request that picked it, and it ignores notifications;
1. the choosing line, trimmed, followed by one newline;
1. everything after the choosing line, byte for byte as `in` gives it, without trimming, skipping, or answering. When
   the choosing line arrived with a read error other than the end of the input, the reader returns that error here.

The selector calls the front end as soon as it has read the choosing line. It does not wait for more input. The front
end writes to the same `out` after every answer the selector wrote. The selector writes nothing after the call.

**Returning.** `Serve` returns:

- what the chosen front end returns;
- the write error when writing an answer fails, at once. No front end is called;
- nil when the input ends before any line picks a front end, after answering every line read. No front end is called;
- the read error when reading fails before the choice, after answering every line read before it. No front end is
  called.

## Side effects and data access

- Side effects: reads `in`, writes answers to `out`, and calls one front end at most.
- Data access: reads a line's `id` and `method`. It creates no model values and imports no component.

## Decisions to know

| Decision                                                                                                            | Reversal |
| ------------------------------------------------------------------------------------------------------------------- | -------- |
| The selector answers `ping` and refused lines itself, with MCP's texts, so nothing an MCP client sees changes       | cheap    |
| Notifications read before the choice reach MCP, so it still sees `notifications/initialized`                        | cheap    |
| The bridge gets no notifications, so its input starts with the request that picked it, as its contract says         | cheap    |
| A `null` line and a non-string method keep MCP's answers today: a notification, and `-32700`                        | cheap    |
| Lines after the choice pass byte for byte. The front end owns its framing from there                                | cheap    |
| The front ends are functions, so the selector imports neither and the entry point does the wiring                   | cheap    |
| `--as`, `LANDLINE_AS`, and the ignored variables are the bridge's and the entry point's concern, not the selector's | cheap    |
| The tests stay behind a build tag until the component exists                                                        | cheap    |

## Properties

- **One choice.** At most one front end is called, at most once.
- **No lost line.** Every line that is not empty and is read before the choice is answered, reaches MCP as a
  notification, or is the choosing line, and never more than one of these. Only the bridge drops notifications.
- **Streaming.** The selector never reads past the choosing line before it calls the front end.

## Not covered

- What either front end does with its input. Their own contracts and tests cover it.
- The start-up order of `landline-mcp`, `--as`, and the ignored-variables notice. The entry point and `bridge/server`
  cover them.
- The MCP front end's answers for the same lines after the choice. It keeps its own.

## Wrong implementations tried

| Wrong implementation                                            | Caught by                                                                           |
| --------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Pick the bridge for `landline` with no slash                    | `TestEveryMethodThatDoesNotStartWithLandlineSlashPicksMCP`                          |
| Ignore case in the prefix                                       | `TestEveryMethodThatDoesNotStartWithLandlineSlashPicksMCP`                          |
| Pick the bridge when `landline/` appears anywhere in the method | `TestEveryMethodThatDoesNotStartWithLandlineSlashPicksMCP`                          |
| Pick the bridge only for `landline/hello`                       | `TestEveryMethodThatStartsWithLandlineSlashPicksTheBridge`                          |
| Pick MCP only for `initialize`, and refuse other methods        | `TestEveryMethodThatDoesNotStartWithLandlineSlashPicksMCP`                          |
| Let `ping` pick MCP                                             | `TestPingIsAnsweredWithItsOwnIDAndPicksNothing`                                     |
| Answer `ping` and also pass it on                               | `TestPingIsAnsweredWithItsOwnIDAndPicksNothing`                                     |
| Answer `ping` with a fixed id, or a `null` result               | `TestPingIsAnsweredWithItsOwnIDAndPicksNothing`                                     |
| Let a batch pick a front end                                    | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Pass a line that is not JSON to MCP                             | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Change the parse error's text or code                           | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Accept an id that is not a string or a number                   | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Treat a `null` id as a notification                             | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Echo a bad id instead of `null`                                 | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Answer a missing method with a `null` id                        | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Let a request with no method pick MCP                           | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Let a `landline/` notification pick the bridge                  | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Drop notifications read before the choice from MCP              | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Pass the notifications after the choosing line                  | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Answer a `ping` notification                                    | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Pass the choosing line untrimmed                                | `TestEmptyLinesBeforeTheChoiceAreSkippedAndTheChoosingLineIsPassedTrimmed`          |
| Pass empty lines read before the choice                         | `TestEmptyLinesBeforeTheChoiceAreSkippedAndTheChoosingLineIsPassedTrimmed`          |
| Trim and skip lines after the choice                            | `TestEverythingAfterTheChoosingLineReachesTheFrontEndByteForByte`                   |
| Pass a last choosing line with no newline as it came            | `TestAChoosingLineWithNoNewlineAtTheEndStillPicksAndReachesTheFrontEndWithOne`      |
| Call MCP when the input ends before a choice                    | `TestInputThatEndsBeforeAChoiceCallsNeitherFrontEndAndReturnsNil`                   |
| Return an error when the input ends before a choice             | `TestInputThatEndsBeforeAChoiceCallsNeitherFrontEndAndReturnsNil`                   |
| Drop a last line with no newline                                | `TestAPingWithNoNewlineAtTheEndIsStillAnswered`                                     |
| Drop the front end's error                                      | `TestTheChosenFrontEndsErrorIsWhatServeReturns`                                     |
| Drop a read error                                               | `TestAReadErrorBeforeTheChoiceIsReturnedAndCallsNeitherFrontEnd`                    |
| Hand the input to MCP on a read error                           | `TestAReadErrorBeforeTheChoiceIsReturnedAndCallsNeitherFrontEnd`                    |
| Read the whole input before choosing                            | `TestTheFrontEndStartsAsSoonAsTheChoosingLineArrivesWithoutWaitingForMoreInput`     |
| Hold the answers until the choice                               | `TestAPingBeforeTheChoiceIsAnsweredWhileTheInputStaysOpen`                          |
| Write an answer with no newline                                 | `TestEachAnswerIsOneLineWithJSONRPCTwo`                                             |
| Leave out `jsonrpc`                                             | `TestEachAnswerIsOneLineWithJSONRPCTwo`                                             |
| Swap the two front ends                                         | `TestALandlineMethodPicksTheBridgeWhichReadsThatRequestAndEverythingAfterIt`        |
| Find the method by a byte search for `"method":"landline/`      | `TestTheMethodIsReadAsJSONWhateverTheKeyOrderSpacingOrEscapes`                      |
| Match `ping` without case or after trimming the method          | `TestEveryMethodThatDoesNotStartWithLandlineSlashPicksMCP`                          |
| Re-encode the id through a number                               | `TestAnAnswerEchoesTheRequestIDExactlyAsSent`                                       |
| Accept a method of any JSON type                                | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Refuse a `null` line as a parse error                           | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Check the method before the id                                  | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Check for a batch before trimming                               | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Pass the notifications to the bridge                            | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Trim only ASCII white space                                     | `TestTrimmingRemovesUnicodeWhiteSpaceAsMCPDoesToday`                                |
| Drop the read error that came with the choosing line            | `TestALastLineThatArrivesWithAReadErrorIsHandledAndTheErrorFollowsIt`               |
| Ignore a write error                                            | `TestAWriteErrorOnAnAnswerIsReturnedAndCallsNeitherFrontEnd`                        |
| Accept a line with more after its JSON value                    | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Match the keys `id` and `method` with their case                | `TestKeysAreMatchedWithoutCaseAsMCPDoesToday`                                       |
| Refuse a line over 64 KiB                                       | `TestALineLongerThanSixtyFourKibibytesIsReadWhole`                                  |
| Answer a ping before checking its id                            | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Check an id by its first byte                                   | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Pass notifications to MCP untrimmed                             | `TestNotificationsBeforeTheChoicePickNothingAndReachMCPFirstInOrderButNotTheBridge` |
| Return a write error only for a ping answer                     | `TestAWriteErrorOnAnAnswerIsReturnedAndCallsNeitherFrontEnd`                        |
| Check the id before the method's type                           | `TestALineMCPRefusesBeforeTheChoiceGetsMCPsAnswerAndPicksNothing`                   |
| Keep the first of a repeated key                                | `TestTheLastOfARepeatedKeyWinsAsMCPDoesToday`                                       |

Each row was run on 2026-11-28 against a reference build kept outside the repository, changed in the one way the row
names, and the named test failed under the race detector. The unchanged build passed the whole suite three times under
the race detector.

## Fixture sources

- The answers `-32700` `parse error`, `-32600` `batch requests are not supported`, `-32600`
  `id must be a string or a number`, `-32600` `method is required`, and `{}` for `ping` are what `mcp/server` answers
  today, in `handleLine` and `dispatch` of `internal/mcp/server/server.go`, which 0260 keeps.
- `initialize` with `protocolVersion` `2025-06-18`, `tools/list`, `tools/call`, `resources/list`, and
  `notifications/initialized` are MCP methods that `mcp/server` reads today.
- `landline/hello` with `bridge` 1 and `harness` `pi`, `landline/describe`, `landline/send`, `landline/agents`, and
  `landline/report` with id `d-1` are from [bridge-protocol.md](../../../docs/reference/bridge-protocol.md).
- Invented values of the documented shape: the ids `1`, `2`, `3`, `4`, `7`, `9`, `p-1`, `r`, `m`, `x`,
  `123456789012345678901`, `1.0`, `-0`, `1e3`, `"a\"b"`, `"\u0041"`, and `""`, the methods `Ping`, `PING`, ` ping`,
  `landline/unknown`, `landline/`, `landline`, `Landline/hello`, `landlinex/hello`, and `x/landline/hello`, the errors
  `the front end stopped`, `standard input broke`, and `standard output closed`, and the front end's line
  `{"from":"mcp"}`.
