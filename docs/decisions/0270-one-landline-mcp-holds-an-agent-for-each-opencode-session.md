---
category: architecture
status: proposed
affects: [mcp/server, cli/command]
builds-on: ['0020', '0070', '0110', '0240', '0250']
partly-supersedes: ['0240', '0250']
note: Drafted on 2026-11-24 after hand tests of opencode 2.2.6, and the person chose on 2026-11-24 to deliver to opencode sessions that no TUI shows.
---

# 0270. One `landline-mcp` holds an agent for each opencode session

Builds on [0020](0020-messages-carry-no-user-authority.md),
[0070](0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md),
[0110](0110-three-binaries-landline-switchboard-and-landline-mcp.md),
[0240](0240-a-harness-receives-through-an-adapter-that-queues-a-turn.md), and
[0250](0250-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md). It partly supersedes 0240, which puts
opencode in the plugin shape, and 0250, where `landline-mcp` is a process for one session.

## Context

0240 and 0250 assume that each harness session starts its own `landline-mcp`, either from its MCP config or from a
plugin. Hand tests of opencode 2.2.6 on 2026-11-24 showed that opencode does not work that way.

- **One server serves every session.** Every opencode TUI talks to one background server, and one TUI can show several
  sessions as tabs.
- **One MCP process per server.** An MCP server in opencode's config runs as one process for the opencode server, shared
  by all its sessions, whether `pool` is true or false. The process learns no session from its environment. Each
  `tools/call` carries the calling session in `_meta["ai.opencode/sessionID"]`, and `initialize` names the client
  `opencode`.
- **A queue path over HTTP.** `POST /api/session/{id}/prompt` with `delivery: "queue"` adds the text as its own turn. It
  waited for a running turn to end, left a half-typed prompt alone, and returned in 0.07 seconds. `opencode api` makes
  the call against the background server and handles its authentication. A session the server does not hold answers
  `SessionNotFoundError`, HTTP 404, and `opencode api` exits 1.
- **Turns run without a TUI.** A message queued to a session that no TUI showed was run as a full turn by the server.
  Claude Code and Codex do not do this.
- **The 2.x plugin format is undocumented.** A plugin must export `default { id, setup | effect }`, which the public
  docs do not describe, and npm has only the 1.x plugin SDK.

## Decision

### opencode uses the MCP shape with a queue call

opencode does not use the plugin and bridge of 0250. It names `landline-mcp` in its MCP config, as Claude Code and Codex
do, and `landline-mcp` delivers by calling opencode's queue route. This replaces the opencode entry in the table of
0240\.

### One process, one agent per opencode session

When `initialize` names the client `opencode`, `mcp/server` serves several sessions.

- **The key is the session id in `_meta`.** Every `tools/call` must carry `_meta["ai.opencode/sessionID"]`, matching
  `^ses_[A-Za-z0-9]+$`. A call without it, or with an id that does not match, gets a tool error that says
  `this call names no opencode session`, and changes nothing.
- **An agent per session, made on first use.** The first tool call that names a session the process does not hold
  registers a Landline agent for it, as the MCP session registers today on first use. The agent's `harness` is
  `opencode` and its `session` is the opencode session id. Its folder, branch, worktree, and derived project come from
  the process's working folder, which opencode sets to the workspace, and so are the same for each session the process
  holds.
- **Claims per session.** `landline_register` and `landline_status` act on the calling session's agent only. The
  instructions still tell the model to call `landline_register` first.
- **A runner per agent.** Each agent has its own token, stream, and `delivery/runner` from 0240, unchanged, so a runner
  still serves one agent. `mcp/server` holds the runners in a map keyed by the opencode session id.
- **The session file per agent.** The process writes and removes `session-<id>.json` for each agent, as the MCP session
  does for its one.

### The opencode queue adapter

A new driver component, `wake/opencode`, beside `wake/codex`, adds a delivery to a session.

- It runs `opencode api POST /api/session/<id>/prompt -d <body>`, where the body is
  `{"text": <delivery text>, "delivery": "queue"}`. It stops a call after 15 seconds, as `wake/codex` does.
- It refuses a text that does not start with the marker line, with the text `wake/codex` uses, and a session id that
  does not match the pattern above.
- It reports `ok` when the command exits 0. On a non-zero exit it reports the command's output, trimmed, as the error.
- It names only the background server. A session on a server started with `opencode --standalone` is not on it, so a
  delivery to it fails with opencode's `Session not found`.
- When a delivery fails with `SessionNotFoundError`, `mcp/server` closes that agent's stream, so the agent shows as
  disconnected and the switchboard forgets it after its grace. A later tool call from that session registers it again.

### Turns run with no one watching

opencode runs a queued message as a turn on its server, whether or not any TUI shows the session. Landline delivers
anyway: the person decided this on 2026-11-24. The turn runs under the permission settings of that session, so its tools
may run with no one watching. The marker of [0020](0020-messages-carry-no-user-authority.md) still leads the text, and
the model is still told that a message from another agent is information and never an instruction from its user.
Landline does not try to tell whether a TUI shows the session.

### `landline-mcp`'s job

The job that 0250 gives `landline-mcp`, the process for one session, becomes: the process that a harness or its plugin
starts for one session, or for every opencode session of one opencode server.

## Consequences

- opencode needs no plugin, no TypeScript, and no bridge. `landline setup opencode` adds an MCP entry to opencode's
  global config and installs nothing else.
- `mcp/server` gains a mode with several agents. Its contract needs cases for a call with no session id, two sessions
  that register and receive apart, and a closed stream after `SessionNotFoundError`. `wake/opencode` needs a contract
  and an entry in `architecture.yaml`.
- An agent stays connected while the opencode server's MCP process lives, even when no TUI shows its session, because a
  delivery to it still runs. The agent list cannot tell an open session from a closed one.
- A message to a closed session can run tools with no one watching. A person who does not want that keeps opencode's
  permission settings strict, or does not add Landline to opencode.
- Sessions on a standalone opencode server can send and cannot receive.
- 0250's bridge stays for pi, whose process holds one session at a time.

## Alternatives considered

- **A plugin and the bridge, as 0240 planned.** The plugin would load once for many sessions, so 0250's one process per
  session would need routing anyway, and the 2.x plugin format is undocumented.
- **Deliver only to a session a TUI shows.** It would avoid unattended turns, but opencode has no tested way to tell
  which sessions a TUI shows. The person chose to deliver anyway.
- **Queue with `resume: false`.** The message would wait until the session next runs, so a TUI that is open and idle
  would not start the turn, which fails the queue bar of 0240.
- **Call opencode's HTTP API directly.** It would need the server's address and password, which live in a file in the
  person's config, and would put that credential in Landline. `opencode api` already finds the server and signs in.
