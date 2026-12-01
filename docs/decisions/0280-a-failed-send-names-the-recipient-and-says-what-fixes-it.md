---
category: behavior
status: accepted
approval: agent
approver: {kind: agent, harness: claude-code, session: 9b0c0ba3-e803-4cd1-80da-ea1f5330fb5e}
author: {kind: agent, harness: claude-code, session: 781bb773-f279-46f1-af55-190bdc277114}
affects: [http/server, mcp/server, bridge/server]
builds-on: ['0050', '0070', '0080', '0250', '0260', '0270']
partly-supersedes: ['0080', '0260', '0270']
partly-superseded-by: ['0300']
note: Drafted on 2026-11-25 after an agent read a recipient's failure as its own, and rewritten on 2026-11-29 for every adapter shape once 0250, 0260 and 0270 reached main. The person approved P9 and C4 as written on 2026-11-25, and said on 2026-11-29 that the agent approval of this rewrite is enough.
---

# 0280. A failed send names the recipient and says what fixes it

## Context

A send that does not land comes back to the sender as one line of text. The switchboard writes some of those lines, and
the recipient's Landline process writes the rest, in its delivery report. The switchboard passes a report's error to the
sender as it came.

On 2026-11-25 an agent sent a message to a Codex session that had connected but never registered its Codex thread. The
recipient's process reported `this session has no way to receive messages`, and the sender's tool result showed exactly
that. The sender read "this session" as its own, concluded that its own channel was broken, and told the person to
reconnect it and perhaps reinstall Landline. The fault was the recipient's, and the fix was a call in the recipient's
session.

The switchboard's own lines have the same gap. `not connected` and `no delivery report` do not say who is not connected
or who did not report, and a sender that sent to one id has to guess that the line is about that id.

Agents are users of Landline, and an agent acts on the text it reads without a person to interpret it. A line that
crosses from one process to another loses the reader's sense of "this" and "here".

## Decision

**Every failure to deliver a send names the recipient by its id, and the switchboard adds the id, because only the
switchboard knows which agent the line is about.** The failures are the statuses `409`, `502`, and `504` of
`POST /v1/send`. The other statuses of a send, `404`, `413`, `422`, and `500`, are about the request before any
delivery, keep their texts, and are not part of this record.

The switchboard answers `POST /v1/send` with these texts. `<id>` is the recipient's id as the sender gave it.

| Status                      | Text                                                                                                                                                                                               |
| --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `409`                       | `<id> is not connected`                                                                                                                                                                            |
| `409`, no version on record | `<id> is not connected: no landline version is on record, so it is a hand-registered id, which can send and cannot receive, or an older landline. Restart its session if it is a landline session` |
| `502`                       | `<id> could not take the message: <reason>`                                                                                                                                                        |
| `504`, wait ended           | `<id> sent no delivery report within <wait>. The message is in the log`                                                                                                                            |
| `504`, sender gave up       | `<id> sent no delivery report before the request ended. The message is in the log`                                                                                                                 |

`<wait>` is the switchboard's configured delivery wait printed as a Go duration, which is `20s` by default and `1.5s`
for a wait of 1500 milliseconds. `<reason>` is the error of the recipient's report with the cleaning and the 256-byte
cap that the switchboard applies today, and the cap applies to the reason alone, before the prefix is added. The result
line that the switchboard appends to the log for the envelope holds the same text the sender saw, and the switchboard's
own notices of a failed delivery, for a send and for an attach challenge, carry the same text. The log's `result` text
changes for new lines, and no program reads it, by C1.

`POST /v1/attach` sends its challenge down the caller's own stream. A challenge is not an envelope and nothing is logged
for it, so its failures use the texts above with the caller's own id in place of `<id>`, the word `challenge` in place
of `message` in the `502` text, and no sentence `The message is in the log` in either `504` text. This replaces the
`could not reach that session: <reason>` wrapper. The `404`, `429`, and other statuses of attach keep their texts.

**A recipient's report says what is wrong with it, in the third person, and says what fixes it when the recipient or its
person can fix it.** A reason never says "this session", "you", or "here". It says "it" for the recipient, and the
switchboard's prefix tells the sender who "it" is. The process that holds the recipient's stream writes the reason,
whichever front end it runs, so the rule is the same for every adapter shape of
[0250](0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md).

A reason that says what the recipient lacks depends on how its client receives. The MCP front end gains one field of
session state, the `clientInfo` name that `initialize` carries, and matches it directly. The name `claude-code` selects
the first row below and the name `codex-mcp-client` the second. Any other name, or none, selects the last. When the
front end has no channel and no registered Codex thread, it reports:

| Adapter shape             | Client      | Reason                                                                                                                                                    |
| ------------------------- | ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| MCP with a push extension | Claude Code | `its Claude Code session was not started with the Landline channel. Its person can restart it with landline claude`                                       |
| MCP with a queue command  | Codex       | `it has not registered its Codex thread. It can call landline_register with codex_thread set to its CODEX_THREAD_ID, then again with the code it is sent` |
| Any other, or none        | Any other   | `it cannot receive: landline-mcp has neither the Landline channel nor a registered Codex thread to deliver through`                                       |

A client with a plugin never reaches this case, because the plugin is the way it receives. The opencode mode of
`mcp/server`, which serves opencode's plugin, reports `it has no way to reach its opencode session` where it has no
opencode waker, in place of `this session has no way to receive messages`, and the bridge front end reports its own
failures below. A record that adds an adapter adds its row to this table. A harness with no row gets the last one, which
is true for every harness. The last row names no fix because none holds for every harness.

A sender then sees, for example:
`a3f9 could not take the message: it has not registered its Codex thread. It can call landline_register with codex_thread set to its CODEX_THREAD_ID, then again with the code it is sent`.

Every other reason that either front end reports follows the same rule:

| Today                                         | Becomes                      | Written by                                                             |
| --------------------------------------------- | ---------------------------- | ---------------------------------------------------------------------- |
| `this session cannot run a Codex wake`        | `it cannot run a Codex wake` | the MCP front end, the bridge front end, and the opencode mode of 0270 |
| `this session has no way to receive messages` | the table above              | the MCP front end                                                      |

This record governs the reasons that the Go front ends write. A reason that a harness plugin writes, such as the pi
plugin's `pi did not take the text; check its model and login`, or a message that a plugin forwards from the harness, is
outside it, and a later record can take it on.

A reason from a wake adapter, such as `codex queue: <error>`, passes through as the adapter wrote it. A report with `ok`
false and an empty error is reported by the MCP front end and the switchboard as `it gave no reason`, so the line never
ends in a colon.

The reasons that are already in the third person stay as they are, such as `the delivery had no text`,
`the stream ended before delivery`, `the session was busy with an earlier delivery`, and
`the plugin did not report the delivery, and it may still arrive`.

A text in an accepted record that quotes `not connected` or `no delivery report` as a response is shorthand for the
response, and `delivery-protocol.md` holds the exact text. This record supersedes the `not connected` text in the
sentence of [0080](0080-the-hub-keeps-only-connected-agents.md) about a sender to an agent in its grace.

The rule governs a text that one process writes and another shows. A text whose reader is the session that holds the
process stays in the second person or says "this session", because there the reader is the one it is about. These do not
change, for example: the bridge's `-32002` message `this session has not reached the Landline switchboard yet`,
`landline/hello already succeeded for this session`, the instructions that a front end gives its client, and the Codex
proof text that `/v1/attach` sends to the session that must answer it. The Codex wake reason changes because a sender
reads it in the report of a send, and the attach caller reads it behind the caller's own id.

The texts are written for agents and people, and no program reads them, by C1. A client shows them after the shared
cleaning step of C2, as it does today.

## Consequences

- A sender knows from the line alone whether the fault is its own or the recipient's, and what the recipient or its
  person must do.
- `docs/reference/delivery-protocol.md` changes its `409`, `502`, and `504` texts, including the attach line of its
  Codex proof section, and adds the reasons above. The acceptance tests that match `not connected`,
  `no delivery report`, `this session has no way to receive messages`, or `this session cannot run a Codex wake` change
  with it, and new tests cover each client's reason and the id in each text.
- `switchboard/server` gains the prefix and the new texts. `mcp/server` gains the client-specific reasons and the third
  person. `bridge/server` and the opencode mode of `mcp/server` report `it cannot run a Codex wake`.
- `docs/reference/bridge-protocol.md` and the `bridge/server` contract change the text of the Codex wake reason. This
  record supersedes the text that [0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md) and
  [0270](0270-one-landline-mcp-holds-an-agent-for-each-opencode-session.md) give for it, and nothing else in them.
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
