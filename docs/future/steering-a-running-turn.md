# Steering a running turn

A direction and not a decision. Nothing here is built, and no record depends on it.
[0240](../decisions/0240-a-harness-receives-through-an-adapter-that-queues-a-turn.md) defines one delivery mode,
`queue`, and leaves room for others. This note says what a second mode, `steer`, would need.

## Why

A session that starts and directs another, such as an orchestrator and its worker, often needs to change the worker's
course while the worker's turn runs. The person gives the orchestrator feedback, and the orchestrator passes it on. A
queued message waits for the turn to end, and by then the worker may have gone a long way in the wrong direction.

## What a harness offers

The Codex app server has a `turn/steer` request. It is in the protocol schema that
`codex app-server generate-json-schema` wrote for Codex 0.167.1 on 2026-11-24, and it takes the id of the turn in
progress. pi is said to have a steering mode beside its follow-up mode, which was not checked. Whether Claude Code
channels and opencode can steer is not checked either. A hand test on 2026-11-24 showed that a Claude Code channel event
sent during a turn waits for the turn to end, so a channel event is a queue and not a steer.

## What a record would have to settle

- **Authority.** A steer changes what an agent does in the middle of its work, which is more than a queued message can.
  The marker of [0020](../decisions/0020-messages-carry-no-user-authority.md) still leads the text, and the record has
  to say how an agent weighs a steer against its user's instructions. This is a security consequence, so a person
  approves the record.
- **Who may steer.** Landline has no parent and child. A project is a claim and proves nothing. The smallest rule that
  proves something is a list of agent ids that the recipient accepts a steer from, set when the session starts or by the
  session itself, in the way `agent full <id>` of
  [0210](../decisions/0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md) names its peers.
- **A refusal or a fallback.** A steer to a harness that cannot steer, or from an id that is not on the list, could fail
  with the reason, or fall back to `queue`. Failing matches 0070, where a send to an agent that is not connected fails
  and the sender decides what to do next.
- **How the sender asks.** A `mode` field on `POST /v1/send` and on `landline_send`, `queue` by default.
- **The adapter's list.** Each adapter states its modes, as 0240 says, and the switchboard learns them at registration
  so it can refuse a steer before it sends one.
