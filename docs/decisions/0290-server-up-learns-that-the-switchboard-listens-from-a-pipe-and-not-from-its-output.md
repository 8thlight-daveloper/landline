---
category: behavior
status: accepted
approval: agent
approver: {kind: agent, harness: claude-code, session: d13b374d-9f12-4587-9076-8983e62d2f88}
author: {kind: agent, harness: claude-code, session: 781bb773-f279-46f1-af55-190bdc277114}
principle: none
affects: [cli/command]
builds-on: ['0190', '0220']
partly-superseded-by: ['0300']
note: Drafted on 2026-11-29 from docs/future/switchboard-readiness-without-reading-its-output.md, at the person's request, who also asked for an agent to approve it and for the build to follow. Three fresh reviewers read it, and the third approved.
---

# 0290. `server up` learns that the switchboard listens from a pipe and not from its output

Builds on [0190](0190-one-toml-config-names-the-switchboard-by-host-and-port.md) and
[0220](0220-the-switchboard-reads-its-settings-from-the-config-and-keeps-machines-json-in-the-data-directory.md).

## Context

`landline server up` starts `landline-switchboard` and must know when it listens, because it saves the address then and
tells the person it is running. It learns this by reading `switchboard.out` until a line begins with
`landline-switchboard: listening on `. That line is written for people. Coding principle C1 in
`docs/reference/coding-principles.md` says a program never depends on text written for people, because a person may
reword it and nothing warns that code depended on it.

[0220](0220-the-switchboard-reads-its-settings-from-the-config-and-keeps-machines-json-in-the-data-directory.md) saw
this and left it, anchoring the match to the start of a line so that a label or a path cannot fake it, and said the wait
needs its own record. Every start goes through the wait: `up`, `restart`, the menu bar's `Start`, and the start that
`rotate-secret` makes when no switchboard runs. All of them call the same function in `cli/command`.

The login unit that `server install` writes does not run `up`, and no program waits for it. It is not part of this
decision.

## Decision

`up` and the switchboard share one fact, that the switchboard has bound its address, through an inherited pipe.

### The pipe

- `up` makes a pipe before it starts the switchboard. It gives the switchboard the write end as an inherited file
  descriptor, sets `LANDLINE_READY_FD` in the switchboard's environment to the number of the descriptor it gave, and
  replaces any `LANDLINE_READY_FD` that `up` itself inherited, so the switchboard sees exactly one. `up` closes its own
  copy of the write end once the switchboard has started, and keeps the read end.
- The switchboard reads `LANDLINE_READY_FD` and removes it from its environment before it opens any file, so a program
  it starts never sees it. The value is valid only when it is 1 to 3 decimal digits, with no sign and no leading zero,
  and its number is 3 to 999. The switchboard accepts the descriptor only when it is open, is a pipe, and is open for
  writing. Then it marks the descriptor close-on-exec and keeps it open without using it.
- The switchboard writes the one byte `1` to the accepted descriptor after it has bound its address and before it serves
  a request, and then closes the descriptor. The byte carries no data. A write or close that fails is ignored.
- A switchboard started without `LANDLINE_READY_FD` writes nothing, and behaves as it does today. A value that is
  invalid, or names a descriptor that is not an open pipe for writing, is ignored. The switchboard does not read, write,
  or close that descriptor, and writes one line to standard error, with its usual `landline-switchboard: ` prefix:
  `LANDLINE_READY_FD is not an open pipe that the switchboard can write to, so it is ignored`. A person who sets the
  variable by hand to a pipe that they own gets the byte and a closed descriptor. That is their own environment, and
  only `up` sets the variable in normal use.
- The channel is for programs. Its format is the variable name, a descriptor number, and the single byte `1`. A change
  to either needs a record.

### What `up` does with it

`up` watches three things for one start: the pipe, the switchboard's exit, and a single 20 second deadline from the
moment the switchboard starts. The deadline covers every wait below.

- **A byte `1` arrives while the switchboard runs.** `up` is ready. It saves the address and prints that the switchboard
  is running at that address, as it does today for a listening switchboard. Any later byte is ignored, and `up` closes
  the read end. A first byte other than `1` is not readiness, and `up` treats it as a closed pipe, as the third case
  below says.
- **The switchboard has exited by the time `up` acts**, with or without a byte. The start failed, because a process that
  is gone does not run. `up` reports the failure as it does today: `the switchboard did not start:`, then the contents
  of `switchboard.out`, and the advice for a taken address when the exit status is `3` and no `--addr` was given, as
  0220 says. The exit status of `up` is `1`. When both signals are ready, the exit wins.
- **The pipe closes before any byte and the switchboard still runs.** The switchboard closed or lost the descriptor
  without listening. `up` stops reading the pipe and waits for the exit or the deadline, whichever comes first.
- **The switchboard exits and the pipe stays open**, because a wrapper or a child of it holds the write end. The exit
  alone ends the wait, as above.
- **The switchboard fails to start**, so that `up` gets an error from the system. `up` closes both ends of the pipe and
  reports the error as it does today.
- **The deadline passes with the switchboard running and no byte.** `up` stops the switchboard as it does today, and
  prints the same failure body as above, then one more line:
  `The switchboard did not report that it listens within 20 seconds. If landline-switchboard is older than landline, run just install.`
  The exit status of `up` is `1`.
- `up` never reads `switchboard.out` to decide whether the switchboard listens. It reads the file only to show it when
  the start fails, as today.

### What does not change

- The switchboard still prints `landline-switchboard: listening on ...` with the same words, for people. No product code
  reads it. [0190](0190-one-toml-config-names-the-switchboard-by-host-and-port.md) still fixes what it shows, and the
  acceptance tests that read it stay as they are, so a rewording needs a record and a change to those tests. Where 0190
  says `up` saves the address after the switchboard reports `listening on`, the byte of this record is that report. The
  refusal lines of [0230](0230-the-person-learns-why-a-signed-request-was-refused.md) and every other line in
  `switchboard.out` are unchanged.
- The exit statuses of 0220, `3` for an address it cannot listen on and `1` for another failure to start, are unchanged.
- The switchboard opens no network listener and writes no secret, key, token, or message to the pipe.
- A switchboard started by the login unit, by a person in a terminal, or by a test gets no pipe and is unaffected.
- The pipe uses an inherited descriptor, as `up` already uses a new session and a file lock. The product runs on Unix.

## Consequences

- `up` no longer depends on text written for people, which ends the open item that 0220 and
  `docs/architecture/components.md` name. No code in the product reads the line any more.
- `landline` and `landline-switchboard` must be the same build, as `just install` makes them. An older switchboard with
  a newer `landline` reports the last line above after 20 seconds and does not run. A bind that takes longer than 20
  seconds gets the same report, and the same line names the one cause that a person can fix.
- `cli/command` makes the pipe and no longer reads the line. The constant for the line's words moves to the
  switchboard's entry point, which still prints it. The entry point gains the code that checks the variable and writes
  the byte. `docs/architecture/components.md` says in its table that `cli/command` makes a pipe and that the
  switchboard's entry point writes one byte to it, and drops the sentence that calls the wait older code to fix.
- Tests that stand in for the switchboard with a script that prints the listening line must write the byte to the
  descriptor named by `LANDLINE_READY_FD` instead. The acceptance test that a label holding the words `listening on`
  cannot fake readiness is replaced by one with a stand-in switchboard on the path that prints the listening line and
  writes no byte, and checks that `up` reports the failure of the deadline and not that the switchboard runs.

## Alternatives considered

- **Keep reading the line.** It is the current behavior, and C1 rules it out. A reworded line would make every start
  report failure after 20 seconds.
- **Poll the switchboard's address until it answers.** It needs no change in the switchboard, but it cannot tell the
  switchboard that `up` started from another process on the same address, and a switchboard that exits after the first
  answer looks the same as one that stays. The pipe tells exactly the process that `up` started.
- **A flag, `--ready-fd`.** The flags of the switchboard are the ones a person types and `landline server up` passes on,
  and a person should never need this one. An environment variable keeps it out of the usage text.
- **A file written next to `switchboard.pid`.** It needs cleanup after a crash, and a stale file from an earlier start
  could make `up` report a switchboard that does not run.
- **Keep the line as a fallback when the pipe is silent.** It brings the dependency back, and the last line above covers
  the one cause of a silent pipe that a person can fix.
