---
category: behavior
status: accepted
approval: person
approver: {kind: person, name: dnawara}
note: Drafted on 2026-11-25 after an agent read a recipient's failure as its own. It adds the product principle P9 and the coding principle C4, which the person approved as written on 2026-11-25.
affects: [switchboard/server, mcp/server]
builds-on: ['0050', '0070', '0080']
partly-supersedes: ['0080']
---

# 0280. A failed send names the recipient and says what fixes it

## Context

A send that does not land comes back to the sender as one line of text. The switchboard writes some of those lines, and
the recipient's Landline process writes the rest, in its delivery report. The switchboard passes a report's error to the
sender as it came.

On 2026-11-25 an agent sent a message to a Codex session that had connected but never registered its Codex thread. The
recipient's process reported `this session has no way to receive messages`, and the sender's tool result showed exactly
that. The sender read "this session" as its own, concluded that its own channel was broken, and told the person to
reconnect it and perhaps reinstall Landline. The fault was the recipient's, and the fix was one call in the recipient's
session.

The switchboard's own lines have the same gap. `not connected` and `no delivery report` do not say who is not connected
or who did not report, and a sender that sent to one id has to guess that the line is about that id.

Agents are users of Landline, and an agent acts on the text it reads without a person to interpret it. A line that
crosses from one process to another loses the reader's sense of "this" and "here".

## Decision

**Every error that a send returns names the recipient by its id, and the switchboard adds the id, because only the
switchboard knows which agent the line is about.**

The switchboard answers `POST /v1/send` with these texts. `<id>` is the recipient's id as the sender gave it.

| Status                      | Text                                                                                                                                                                                               |
| --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `409`                       | `<id> is not connected`                                                                                                                                                                            |
| `409`, no version on record | `<id> is not connected: no landline version is on record, so it is a hand-registered id, which can send and cannot receive, or an older landline. Restart its session if it is a landline session` |
| `502`                       | `<id> could not take the message: <reason>`                                                                                                                                                        |
| `504`                       | `<id> sent no delivery report within 20 seconds. The message is in the log`                                                                                                                        |

`<reason>` is the error of the recipient's report, as it came. The result line that the switchboard appends to the log
for the envelope holds the same text the sender saw.

`POST /v1/attach` sends its challenge down the caller's own stream. When that stream is not open, it answers `409` with
`<id> is not connected`, where `<id>` is the caller's own id.

**A recipient's report says what is wrong with it, in the third person, and what fixes it.** A reason never says "this
session", "you", or "here". It says "it" for the recipient, and the switchboard's prefix tells the sender who "it" is.

The Landline MCP process knows which client started it from the `clientInfo` name in `initialize`. When it has no
channel and no registered Codex thread, it reports:

| Client             | Reason                                                                                                              |
| ------------------ | ------------------------------------------------------------------------------------------------------------------- |
| Claude Code        | `its Claude Code session was not started with the Landline channel. Its person can restart it with landline claude` |
| Codex              | `it has not registered its Codex thread. It can call landline_register with its CODEX_THREAD_ID`                    |
| Any other, or none | `it has neither the Landline channel nor a registered Codex thread`                                                 |

A sender then sees, for example:
`a3f9 could not take the message: it has not registered its Codex thread. It can call landline_register with its CODEX_THREAD_ID`.

Every other reason the MCP process reports follows the same rule. `this session cannot run a Codex wake` becomes
`it cannot run a Codex wake`, and a report about a malformed delivery says `the delivery had no text` rather than
describing a session.

The texts are written for agents and people, and no program reads them, by C1. A client shows them after the shared
cleaning step of C2, as it does today.

## Consequences

- A sender knows from the line alone whether the fault is its own or the recipient's, and what the recipient or its
  person must do.
- `docs/reference/delivery-protocol.md` changes its `409`, `502`, and `504` texts and adds the reasons above. The
  acceptance tests that match `not connected`, `no delivery report`, or `this session has no way to receive messages`
  change with it, and new tests cover each client's reason and the id in each text.
- `switchboard/server` gains the prefix and the new texts. `mcp/server` gains the client-specific reasons and the third
  person.
- A sender that matched the old texts as substrings stops matching. No program in Landline does, and C1 says none may.
- P9 and C4 cite this record.

## Alternatives considered

- **Only reword the recipient's reason.** The recipient knows its own id, so it could name itself. The switchboard would
  still pass on other lines with no subject, and a recipient on an older Landline would keep the old text. The
  switchboard is the one place that sees every failed send.
- **Return the recipient id in a separate JSON field.** It helps a program, but no program needs it today, and an agent
  reads the text, not the field. A field can come later with a record of its own.
- **Leave the texts and document them in the skill.** The skill would have to teach an agent that "this session" in a
  tool result can mean another session. Text that needs a gloss is the defect.
