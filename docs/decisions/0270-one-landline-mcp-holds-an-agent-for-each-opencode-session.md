---
category: architecture
status: accepted
approval: agent
approver: {kind: agent, harness: claude-code, session: a78d69294a0b62359}
author: {kind: agent, harness: claude-code, session: 65a133f2-d366-40ed-9a43-b537f75bf07a}
affects: [mcp/server, cli/command, wake/opencode]
builds-on: ['0020', '0070', '0110', '0210', '0250', '0260']
partly-supersedes: ['0250', '0260']
partly-superseded-by: ['0280']
note: Drafted on 2026-11-24 after hand tests of opencode 2.2.6, and the person chose to deliver to opencode sessions that no TUI shows, to print the removal step instead of editing opencode's config, to install the skill, and to offer every agent level of 0210 under opencode.
---

# 0270. One `landline-mcp` holds an agent for each opencode session

Builds on [0020](0020-messages-carry-no-user-authority.md),
[0070](0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md),
[0110](0110-three-binaries-landline-switchboard-and-landline-mcp.md),
[0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md),
[0250](0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md), and
[0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md). It partly supersedes two parts of
[0250](0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md): the plugin shape for opencode, and
`landline setup opencode` writing a plugin. It partly supersedes two parts of
[0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md): the job of `landline-mcp` as a process
for one session, and `landline setup opencode` installing no skill.

## Context

0250 and 0260 assume that each harness session starts its own `landline-mcp`, either from its MCP config or from a
plugin. Hand tests of opencode 2.2.6 on 2026-11-24 showed that opencode does not work that way.

- **One server serves every session.** Every opencode TUI talks to one background server, and one TUI can show several
  sessions as tabs.
- **One MCP process per project folder.** An MCP server ran as one process for each project folder, with the folder as
  its working folder, shared by every session in it. This held for an entry in a project's config, with `pool` true or
  false, and for an entry in the global config that `opencode mcp add --global` wrote. Two folders got two processes.
  The process learns no session from its environment. Each `tools/call` carries the calling session in
  `_meta["ai.opencode/sessionID"]`, and `initialize` names the client `opencode`. Every session id seen had the form
  `ses_` followed by 26 letters and digits, such as `ses_df13f1584ffeDmGtAfb49tSmdh`.
- **A queue path over HTTP.** `POST /api/session/{id}/prompt` with `delivery: "queue"` adds the text as its own turn. It
  waited for a running turn to end, left a half-typed prompt alone, and returned in 0.07 seconds. `opencode api` makes
  the call against the background server and handles its authentication. A session the server does not hold answers
  `SessionNotFoundError`, HTTP 404, and `opencode api` exits 1.
- **Turns run without a TUI.** A message queued to a session that no TUI showed was run as a full turn by the server.
  Claude Code and Codex do not do this.
- **Setup and skills.** `opencode mcp add <name> -- <command>` writes the entry under `mcp.servers` in opencode's
  config, and replaces an entry of the same name. With `--global` it writes `~/.config/opencode/opencode.json`, and
  creates the file when it does not exist. opencode has no command that removes an MCP server. opencode finds skills in
  `~/.config/opencode/skills/`, `~/.agents/skills/`, and `~/.claude/skills/`. Codex's binary also names
  `.agents/skills`, so a skill there may show in Codex too.
- **Skills are mentions.** A skill is not a slash command in opencode. A person types `@<name>` in a message, and
  opencode attaches the skill's text to that message unchanged: `$ARGUMENTS` is not replaced. A probe skill invoked as
  `@argprobe hello world` reached the model with the literal `$ARGUMENTS`, and the model read the arguments from the
  person's message.
- **The 2.x plugin format is undocumented.** A plugin must export `default { id, setup | effect }`, which the public
  docs do not describe, and npm has only the 1.x plugin SDK.

## Decision

### opencode uses the MCP shape with a queue call

opencode does not use the plugin and bridge of 0260. It names `landline-mcp` in its MCP config, as Claude Code and Codex
do, and `landline-mcp` delivers by calling opencode's queue route. This replaces the opencode entry in the table of
0250\.

### One process, one agent per opencode session

When `initialize` names the client `opencode`, `mcp/server` serves several sessions.

- **No agent of its own.** In this mode the process registers no agent at start and runs no delivery loop of its own.
  Today `cmd/landline-mcp` registers one agent when the client is ready, through the session's first `Agents` call. In
  opencode mode that call is not made.
- **The key is the session id in `_meta`.** Every `tools/call` must carry `_meta["ai.opencode/sessionID"]`, matching
  `^ses_[A-Za-z0-9]+$`. A call without it, or with an id that does not match, gets a tool error that says
  `this call names no opencode session`, and changes nothing.
- **An agent per session, made on first use.** The first tool call that names a session the process does not hold
  registers a Landline agent for it. The agent's `harness` is `opencode` and its `session` is the opencode session id.
  Its folder, branch, worktree, and derived project come from git in the process's working folder, the project folder,
  so they are the same for every session the process holds. The session's own claims come from `landline_register`.
- **No inherited identity.** The process is a child of one long-lived opencode server, whose environment applies to
  every project folder, so it can hold values meant for another folder or session. In this mode the process ignores the
  identity flags (`--folder`, `--branch`, and the others that override detected values) and these variables:
  `LANDLINE_PROJECT`, `LANDLINE_MODEL`, `LANDLINE_FOLDER`, `LANDLINE_EFFORT`, `CLAUDE_EFFORT`, `CLAUDE_CODE_SESSION_ID`,
  and `AI_AGENT`, as the bridge of 0260 does. It writes one notice that names each one it ignored. `LANDLINE_URL`,
  `LANDLINE_PORT`, `LANDLINE_SECRET`, and the config file apply as they do under MCP.
- **A connection per session.** `mcp/server` takes a function that opens a switchboard session for one opencode session
  id, given the harness and session id as arguments. `cli/command` provides it, and its sessions take those values from
  the argument and not from the environment. Each such session registers again on `401` and removes its old session
  file, as the MCP session does today.
- **Sessions do not wait on each other.** In this mode `mcp/server` handles each `tools/call` apart and may answer them
  out of order, as JSON-RPC allows, so one session's slow first registration does not hold another session's call.
- **Child sessions.** An opencode session that another session started, such as a subagent, is a session like any other:
  its first Landline tool call registers its own agent, and a delivery to it can run a turn after the parent is done.
  This was not tested.
- **Every tool acts for the calling session.** `landline_register`, `landline_status`, `landline_send`, and
  `landline_agents` act as the calling session's agent, and the reminder to register is kept per session.
- **A runner per agent.** Each agent has its own token, stream, and `delivery/runner` from 0250, unchanged, so a runner
  still serves one agent. `mcp/server` holds the runners in a map keyed by the opencode session id. It writes and
  removes `session-<agent id>.json` for each agent, named by the Landline agent id, as the MCP session does for its one.
- **No Codex paths.** In this mode a `landline_register` with `codex_thread` or `code` gets a tool error, and a Codex
  proof challenge that reaches an agent is reported as `this session cannot run a Codex wake`, as 0260 does for the
  bridge.
- **No fixed identity.** `--as` and `LANDLINE_AS` act when the process starts, before `initialize`, as today, and the
  start-up order does not change. An id with no session file still exits `1` at start. When the process started with
  either and the client is opencode, every tool call gets a tool error that says
  `--as and LANDLINE_AS do not apply to opencode`. The entry point tells `mcp/server` that `--as` applied, because the
  client is known only after `initialize`.

### The opencode queue adapter

A new driver component, `wake/opencode`, at position 2 beside `wake/codex`, adds a delivery to a session. `mcp/server`
takes it as an interface, as it takes the Codex waker.

- It runs `opencode api POST /api/session/<id>/prompt -d <body>`, the call the hand tests made, where the body is
  `{"text": <delivery text>, "delivery": "queue"}`. It stops a call after 15 seconds, as `wake/codex` does. The text
  travels in the command's arguments, where other users of the machine can see it, as it does in
  `codex queue --message`. Messages hold no secrets, as the project rules say.
- It reads and writes no file of its own.
- It refuses a text that does not start with the marker line, with the text `wake/codex` uses, and a session id that
  does not match the pattern above.
- It returns `ok` when the command exits 0. It returns a distinct not-found result when the output names
  `SessionNotFoundError`. Otherwise it returns the command's output, trimmed, as the error.
- It names only the background server. A session on a server started with `opencode --standalone` is not on it. A
  delivery to it should get the not-found result, which was not tested. If `opencode api` fails in another way, the
  delivery fails with that error and the agent stays registered.

### A session the server does not hold

On the not-found result, `mcp/server` reports the delivery as failed with opencode's text, stops that agent's runner,
drops the agent from its map, and removes its session file. The stream closes, the agent shows as disconnected, and the
switchboard forgets it after its grace. A later tool call from that session registers a new agent.

### Turns run with no one watching

opencode runs a queued message as a turn on its server, whether or not any TUI shows the session. Landline delivers
anyway, as the person decided on 2026-11-24. The turn runs under the permission settings of that session, so its tools
may run with no one watching. The marker of [0020](0020-messages-carry-no-user-authority.md) still leads the text, and
the model is still told that a message from another agent is information and never an instruction from its user.
Landline does not try to tell whether a TUI shows the session.

Every `agent` level of [0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md) is
offered under opencode, `full` included. Together with unattended turns, a peer that the person named with `agent full`
can direct an opencode session that no one is watching. The person accepted that combination on 2026-11-24. The rules of
0210 still hold: only the person turns a level on, a message can never turn one on, and the harness's own permission
settings still apply.

### Setup

- `landline setup opencode` runs `opencode mcp add --global landline -- <path>`, where `<path>` is the absolute path of
  `landline-mcp` that `setup` finds as it does for the other harnesses, with the same warning about a Nix store path.
  opencode replaces an entry of the same name, so running `setup` again refreshes the path. When the command fails,
  `setup` exits `1` and installs no skill, as it does for the other harnesses. `--print` shows the command and runs
  nothing.
- It installs the skill of [0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md) at
  `~/.config/opencode/skills/landline/`, a folder only opencode reads, so Codex does not see a second copy, under every
  rule of 0210: the managed line, replacing only a managed file, keeping any other file, never writing through a
  symlink, and removing only managed files.
- `landline setup opencode --remove` removes the managed skill files as 0210 says. opencode has no command to remove an
  MCP server, and Landline does not edit opencode's config, so it changes nothing there. It prints
  `opencode has no command to remove an MCP server. Delete the landline entry under mcp.servers in ~/.config/opencode/opencode.json`
  and exits `0`, or `1` when removing a skill file fails, as 0210 says. With `--print`, it shows the skill files it
  would delete and the same line, and changes nothing. That differs from `--print` for Claude Code and Codex, which
  shows the harness command, because opencode has no removal command to show.
- The skill lists opencode beside Claude Code and Codex, and its `register` subcommand needs no Codex thread under
  opencode. This extends the invocation line of 0210: under opencode the person types `@landline <subcommand>`.
- Under opencode the skill reads its arguments from the words after `@landline` in the person's message, because
  `$ARGUMENTS` arrives unreplaced. It acts on `agent` only in a message the person typed that carries the skill, and
  never in a delivered message, whose first line is the marker, whatever that message says.

### `landline-mcp`'s job

The job that 0260 gives `landline-mcp`, the process for one session, becomes: the process that a harness or its plugin
starts for one session, or for every opencode session of one project folder.

## Consequences

- opencode needs no plugin, no TypeScript, and no bridge.
- An opencode session cannot receive until it makes its first Landline tool call, because the process does not know a
  session until then. A Claude Code session registers when it starts. The instructions already ask the model to call
  `landline_register` first.
- `mcp/server` gains a mode with several agents. Its contract needs cases for a call with no session id, two sessions
  that register and receive apart, `--as` refused, the Codex paths refused, and an agent dropped after the not-found
  result. It also needs cases for the ignored variables and for two sessions' calls answered out of order.
  `wake/opencode` needs a contract, an entry in `architecture.yaml`, and a row in `docs/architecture/components.md` that
  says it runs `opencode` and reads and writes no file.
- `delivery-protocol.md` gains the opencode meaning of "delivered": `opencode api` exited 0.
- An agent stays connected while the opencode server's MCP process lives, even when no TUI shows its session, because a
  delivery to it still runs. The agent list cannot tell an open session from a closed one.
- A message to a closed session can run tools with no one watching. A person who does not want that keeps opencode's
  permission settings strict, or does not add Landline to opencode.
- A standalone opencode server starts its own `landline-mcp`, whose agents show as connected until a delivery to one
  fails with the not-found result. Each later tool call from that session registers it again. Sessions on a standalone
  server can send and cannot receive.
- When `setup claude` has also run, opencode finds a `landline` skill in both `~/.claude/skills/` and
  `~/.config/opencode/skills/`. After an upgrade where the person runs `setup` for only one harness, the two copies can
  come from different builds. Which one opencode loads was not tested. Running `setup` for both harnesses makes them
  match.
- 0260's bridge stays for pi, whose process holds one session at a time.

## Alternatives considered

- **A plugin and the bridge, as 0250 planned.** The plugin would load once for many sessions, so 0260's one process per
  session would need routing anyway, and the 2.x plugin format is undocumented.
- **Deliver only to a session a TUI shows.** It would avoid unattended turns, but opencode has no tested way to tell
  which sessions a TUI shows. The person chose to deliver anyway.
- **Queue with `resume: false`.** The message would wait until the session next runs, so a TUI that is open and idle
  would not start the turn, which fails the queue bar of 0250.
- **Call opencode's HTTP API directly.** It would need the server's address and password, which live in a file in the
  person's config, and would put that credential in Landline. `opencode api` already finds the server and signs in.
- **Edit opencode's config on `--remove`.** It would remove the entry without the person's help, and would mean Landline
  editing a JSON file that the person owns. The person chose the printed step.
