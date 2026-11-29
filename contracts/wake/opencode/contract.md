# wake/opencode

Component: `wake/opencode`. Issue: none yet.

The opencode queue adapter
([0270](../../../docs/decisions/0270-one-landline-mcp-holds-an-agent-for-each-opencode-session.md), "The opencode queue
adapter"). It adds one delivery to one opencode session as a queued turn, through opencode's own queue route, in the
`queue` mode of 0250. It is a driver at position 2, beside `wake/codex`: it runs the `opencode` command and reads and
writes no file. `mcp/server` takes it as an interface, as it takes the Codex waker, and decides what a result means for
the agent.

The contract tests carry the build tag `contract_wake_opencode` until the component exists, so that `go test ./...`
builds without it. The builder removes the tag from the three test files.

## Interface

`api.go` defines `Run` and `Waker`. The wiring test builds a waker with `NewWith(run)`, `NewWithin(limit)`, and `New()`,
and reads `ErrSessionNotFound` and `CallLimit` from the component. `CallLimit` is a constant of type `time.Duration`.

- `Run` runs one command, `name` with `args`, and returns its combined output and its error. A non-nil error means the
  command did not exit 0.
- `NewWith(run)` makes a waker that runs commands through `run`. `NewWithin(limit)` makes one that runs them as
  processes found on `PATH`, returns their standard output and standard error together, and stops a call after `limit`.
  `New()` is `NewWithin(CallLimit)`. `CallLimit` is 15 seconds, as in `wake/codex`.
- `Wake(session, text)` adds `text` to the opencode session `session` and returns nil once opencode has queued it.
- `ErrSessionNotFound` is the error that the not-found result matches under `errors.Is`.

## Rules

**The session id.** `session` must match `^ses_[A-Za-z0-9]+$` as given, with nothing trimmed. Otherwise `Wake` returns
an error whose text has `opencode session`, does not match `ErrSessionNotFound`, and runs nothing. The id is checked
before the text.

**The marker.** `text` must start with `[landline] ` and the marker of 0020, `model.Marker`, followed at once by a
newline, `\n`, with nothing else on that line and no carriage return. Otherwise `Wake` returns the error
`refusing to wake with text that lacks the landline marker`, the text `wake/codex` uses, and runs nothing.

**The call.** `Wake` runs one command:

```text
opencode api POST /api/session/<session>/prompt -d <body>
```

`<body>` is a JSON object with exactly two fields: `text`, the delivery text byte for byte, and `delivery`, the string
`queue`. Any valid JSON encoding of that object is fine. The text travels in the command's arguments, as it does in
`codex queue --message`, and messages hold no secrets, as the project rules say.

**The result.**

- The command exits 0: `Wake` returns nil, whatever the output says. `Wake` runs the command once and never retries it,
  whatever the result, because a failed call may still have queued the text.
- The command fails and its output, trimmed, contains `SessionNotFoundError` anywhere, with that case: `Wake` returns an
  error that matches `ErrSessionNotFound` and whose text is that trimmed output, opencode's own text.
- The command fails in any other way: `Wake` returns an error whose text is the trimmed output, and does not match
  `ErrSessionNotFound`. When the trimmed output is empty, the text is the run error's text. The run error's text is
  never searched for `SessionNotFoundError`.

## Side effects and data access

- Side effects: runs `opencode` once for each `Wake` that passes both checks.
- Data access: reads the session id and the text. It reads and writes no file and creates no model values.

## Decisions to know

| Decision                                                                                                  | Reversal |
| --------------------------------------------------------------------------------------------------------- | -------- |
| The waker checks the id and the marker itself, so a wrong caller cannot reach `opencode`                  | cheap    |
| The not-found result's text is opencode's own, so `mcp/server` reports the delivery failed with that text | cheap    |
| Not-found is known by the error name in the output of a failed run, the only signal the hand tests had    | cheap    |
| A run that exits 0 is delivered, whatever it prints, as `codex queue` is                                  | cheap    |
| The call limit is the 15 seconds of `wake/codex`                                                          | cheap    |
| The tests stay behind a build tag until the component exists                                              | cheap    |

## Properties

- **No call on a refusal.** A refused id or text never runs `opencode`.
- **One call.** A `Wake` that passes the checks runs exactly one command.

## Not covered

- What `mcp/server` does with a result: reporting, stopping the agent's runner, and removing its session file, which
  0270's "A session the server does not hold" gives to `mcp/server`.
- A session on a standalone opencode server, which 0270 says was not tested.

## Wrong implementations tried

| Wrong implementation                                                  | Caught by                                                                                 |
| --------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| Run another binary                                                    | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Run `opencode run` instead of `opencode api`                          | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Use `GET`                                                             | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Call `/message` instead of `/prompt`                                  | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Pass the body with `--data`                                           | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Ask for `steer` instead of `queue`                                    | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Leave out `delivery`                                                  | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Add a field to the body                                               | `TestWakeRunsOpencodeAPIPromptForTheSessionWithTheTextQueued`                             |
| Trim the text                                                         | `TestTheTextReachesTheBodyByteForByte`                                                    |
| Build the body by hand, escaping only newlines                        | `TestTheTextReachesTheBodyByteForByte`                                                    |
| Match the id pattern anywhere in the string                           | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Allow an empty id after `ses_`                                        | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Allow `-` or `_` after `ses_`                                         | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Ignore case in the id                                                 | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Trim the id before checking it                                        | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Refuse only an empty id                                               | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Refuse a bad id with the not-found result                             | `TestASessionIDThatDoesNotMatchThePatternIsRefusedWithoutRunningOpencode`                 |
| Skip the marker check                                                 | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Accept the marker line anywhere in the text                           | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Accept the marker without `[landline] `                               | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Accept the marker with no newline after it                            | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Check the marker after trimming the text                              | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Refuse with the bridge's text instead of `wake/codex`'s               | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Never return the not-found result                                     | `TestAFailureThatNamesSessionNotFoundErrorMatchesErrSessionNotFoundAndIsTheTrimmedOutput` |
| Prefix the not-found text                                             | `TestAFailureThatNamesSessionNotFoundErrorMatchesErrSessionNotFoundAndIsTheTrimmedOutput` |
| Keep the not-found output untrimmed                                   | `TestAFailureThatNamesSessionNotFoundErrorMatchesErrSessionNotFoundAndIsTheTrimmedOutput` |
| Know not-found by `SessionNotFound` alone                             | `TestSessionNotFoundErrorIsMatchedOnlyAsTheWholeNameWithItsCaseInTheOutput`               |
| Look for not-found in the output of a run that exited 0               | `TestARunThatExitsZeroIsDeliveredWhateverItPrints`                                        |
| Treat every failure as not-found                                      | `TestAnyOtherFailureIsTheTrimmedOutputAndDoesNotMatchErrSessionNotFound`                  |
| Wrap the run error around the output                                  | `TestAnyOtherFailureIsTheTrimmedOutputAndDoesNotMatchErrSessionNotFound`                  |
| Keep the output untrimmed                                             | `TestAnyOtherFailureIsTheTrimmedOutputAndDoesNotMatchErrSessionNotFound`                  |
| Return an empty error when there is no output                         | `TestAFailureWithNoOutputIsTheRunErrorsText`                                              |
| Ignore a failure whose output does not say `Error`                    | `TestAFailureWithNoOutputIsTheRunErrorsText`                                              |
| Stop a call after 30 seconds                                          | `TestTheCallLimitIsFifteenSeconds`                                                        |
| Retry once after a failure                                            | `TestAFailureThatNamesSessionNotFoundErrorMatchesErrSessionNotFoundAndIsTheTrimmedOutput` |
| Check the text before the session id                                  | `TestTheSessionIDIsCheckedBeforeTheText`                                                  |
| Fail a run that exits 0 and prints `Error:`                           | `TestARunThatExitsZeroIsDeliveredWhateverItPrints`                                        |
| Match `SessionNotFoundError` without case                             | `TestSessionNotFoundErrorIsMatchedOnlyAsTheWholeNameWithItsCaseInTheOutput`               |
| Look for `SessionNotFoundError` in the run error's text               | `TestSessionNotFoundErrorIsMatchedOnlyAsTheWholeNameWithItsCaseInTheOutput`               |
| Accept a first line that starts with the marker and has more after it | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Accept `\r\n` after the marker                                        | `TestATextWithoutTheMarkerLineIsRefusedWithWakeCodexsTextWithoutRunningOpencode`          |
| Match `SessionNotFoundError` only at the start of the output          | `TestSessionNotFoundErrorAnywhereInTheOutputIsTheNotFoundResult`                          |
| Refuse a text of only the marker line                                 | `TestATextOfOnlyTheMarkerLineIsDelivered`                                                 |
| `New()` runs a function that does nothing                             | `TestTheDefaultWakerRunsOpencodeOnThePathWithTheFiveArguments`                            |
| `New()` keeps only standard output                                    | `TestTheDefaultWakerReadsSessionNotFoundErrorFromStandardError`                           |
| `New()` never stops a hung call                                       | `TestAHungOpencodeIsStoppedAtTheLimit`                                                    |
| `New()` keeps only standard error                                     | `TestTheDefaultWakerReadsSessionNotFoundErrorFromStandardOutput`                          |
| `New()` stops a call after 60 seconds                                 | `TestTheDefaultWakerStopsAHungOpencodeAfterFifteenSeconds`                                |

Each row was run on 2026-11-28 against a reference build kept outside the repository, changed in the one way the row
names, and the named test failed under the race detector. The unchanged build passed the whole suite three times under
the race detector.

## Fixture sources

- The command `opencode api POST /api/session/<id>/prompt -d <body>`, the body fields `text` and `delivery: "queue"`,
  the id pattern `^ses_[A-Za-z0-9]+$`, the name `SessionNotFoundError`, and the 15 second limit are from 0270.
- The marker refusal text and the `[landline] ` prefix are what `wake/codex` uses today, in `internal/wake/codex`.
- Invented values of the documented shape: the session ids `ses_2a9Fq7` and `ses_A1`, the text `from alpha: hello`, the
  outputs `Error: SessionNotFoundError: session ses_A1 not found`, `connect ECONNREFUSED 127.0.0.1:4096`,
  `{"info":"SessionNotFoundError was cleared"}`, `Error: boom`, `SessionNotFound: no`, `sessionnotfounderror: no`, and
  `something failed`, the session id `bad id`, the text `no marker`, and the run errors `exit status 1`,
  `SessionNotFoundError`, and `exec: "opencode": executable file not found in $PATH`.
