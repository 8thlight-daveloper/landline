---
category: architecture
status: accepted
approval: agent
approver: {kind: agent, harness: claude-code, session: affec525d27d0f8d6}
author: {kind: agent, harness: claude-code, session: 65a133f2-d366-40ed-9a43-b537f75bf07a}
affects: [mcp/server, wake/codex, cli/command, delivery/runner, bridge/server, protocol/selector]
builds-on: ['0020', '0070', '0110', '0210']
partly-supersedes: ['0030', '0070']
partly-superseded-by: ['0270']
note: Drafted on 2026-11-24, and the person approved its TypeScript plugins tested with the Node test runner, the plugin that setup installs, and the queue bar on 2026-11-24.
---

# 0250. A harness receives through an adapter that queues a turn

Builds on [0020](0020-messages-carry-no-user-authority.md),
[0070](0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md),
[0110](0110-three-binaries-landline-switchboard-and-landline-mcp.md), and
[0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md). It partly supersedes
[0030](0030-wake-adapters-per-harness.md), where a wake adapter is the one kind of delivery adapter, and a harness
either has one or cannot receive. `Wake(target, text)` itself stays. It partly supersedes
[0070](0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md), where a harness joins Landline by adding one
delivery adapter that the MCP process can run.
[0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md) defines the bridge that the plugin shape
below uses.

## Context

Any harness that can call an MCP tool can call `landline_send`. Receiving needs more. Each harness has its own way to
put text in front of a running session, and `landline-mcp` holds both ways it knows:

- Claude Code turns a `notifications/claude/channel` notification into a turn. This is a Claude extension to MCP.
- Codex has no such notification, so `landline-mcp` runs `codex queue` through `wake/codex`.

Two harnesses people ask for do not fit that shape.

- **opencode** speaks MCP, so it can send today. Its way to add a turn to a running session is its plugin API, which a
  TypeScript plugin inside the harness calls. An MCP child process cannot reach it.
- **pi** has no MCP by design. A TypeScript extension registers its tools and adds messages to the session.

0070 assumed every harness starts `landline-mcp` as an MCP server. A plugin harness starts its own plugin, and the
plugin is what can deliver.

A delivery path can also go wrong in ways that break [0020](0020-messages-carry-no-user-authority.md) or the person's
work. A path that writes into the input box mixes a message with a half-typed prompt, and can answer a permission prompt
on the person's behalf. [0030](0030-wake-adapters-per-harness.md) rejected driving a terminal for that reason.

Hand tests on 2026-11-24 checked the two paths that exist:

- **Codex 0.167.1, `codex queue`.** A message queued while a turn ran waited for the turn to end and then ran as its own
  turn. A message queued while the person had a half-typed prompt ran as its own turn, and the prompt stayed in the
  input box.
- **Claude Code 2.1.322, a channel event from `landline-mcp --channel`.** The same two cases gave the same results. The
  sender's `landline_send` returned "delivered" at once, while the message waited for the turn.

opencode and pi were not tested. Their plugin APIs are known from their documentation only.

## Decision

### An adapter puts a delivery in front of one session

A harness adapter takes the rendered text of one delivery and adds it to one session. Each adapter states the delivery
modes it supports. This record defines one mode, `queue`, and every adapter supports it. A later record may add others.

### The `queue` mode

A delivery in `queue` mode becomes one separate turn through the harness's own message queue.

- It waits for a turn in progress to end. It never interrupts or steers a turn.
- It never writes into the input box or the terminal, so a half-typed prompt stays as the person left it, and a
  permission prompt never takes the text as its answer.
- The text is the delivery `text`, byte for byte. Its first line is the marker of
  [0020](0020-messages-carry-no-user-authority.md). Each front end refuses a text that does not start with the marker
  line before its adapter acts, and reports the refusal. The MCP front end keeps the checks it has today, in the channel
  writer and in `wake/codex`, with their texts. The bridge front end checks before it sends the text to the plugin, with
  the channel writer's text, `the delivery text lacks the landline marker`. A plugin's tests check that it passes the
  text on unchanged.
- "Delivered" keeps the meaning that `delivery-protocol.md` gives each path: the channel event was written,
  `codex queue` returned 0, or the plugin reported that the harness took the text. It never means the agent read it.

**A harness without a `queue` path does not receive.** It can still send if it speaks MCP. Landline adds no adapter for
it, whatever else it offers. This is the bar a harness must clear before Landline supports delivery to it.

**A hand test shows the bar is met before an adapter is built.** The test sends a message while a turn runs and while
the person has a half-typed prompt, as above, and the adapter's build issue links the result. Claude Code and Codex have
passed. opencode and pi have not been tested, so their adapters wait for that test.

### Three shapes of adapter

| Shape                     | Harness      | Who starts `landline-mcp`              | How the text arrives                            |
| ------------------------- | ------------ | -------------------------------------- | ----------------------------------------------- |
| MCP with a push extension | Claude Code  | The harness, from its MCP config       | A channel notification on the MCP stream        |
| MCP with a queue command  | Codex        | The harness, from its MCP config       | `landline-mcp` runs the harness's queue command |
| Plugin with the bridge    | opencode, pi | The Landline plugin inside the harness | The plugin calls the harness's own queue API    |

The first two exist today and do not change. The third is new, its harnesses wait for the hand test above, and it uses
the bridge of [0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md).

### One delivery core, two front ends

Holding the stream, reconnecting with backoff, and reporting are one job, whatever the harness. The Codex proof stays
with the MCP front end, which owns the Codex waker. Today they live in the delivery loop of `mcp/server`. Registration
stays in the session of `cli/command`, where it is today. That session gains a way to take its claims, its harness, its
session id, and its working folder from `hello`. Today it takes the harness from the MCP client name or `AI_AGENT`, the
session id from `CLAUDE_CODE_SESSION_ID`, and the folder from `--folder`, `LANDLINE_FOLDER`, or the process's own
working folder.

- The loop moves into a new driver component, `delivery/runner`, at position 3. It depends on no component, and takes
  its switchboard client as an interface, as `mcp/server` does today. It holds the stream, reconnects with backoff, and
  hands each delivery to a handler that the front end gives it, with the time it read the delivery. The handler gets a
  way to report that delivery at any later time, once. The runner does not read the next delivery until the handler
  returns.
- The MCP front end's handler delivers and reports before it returns, so `landline-mcp` under MCP still reads one
  delivery at a time, as today. The bridge front end's handler queues the delivery and returns at once, so the bridge
  can keep the per-delivery limits of 0260. The marker check and each limit belong to the front end, not the runner.
- `mcp/server` moves to position 4 and depends on `delivery/runner`. It keeps the MCP tools.
- The bridge front end is a new driver component, `bridge/server`, at position 4, which depends on `delivery/runner`.
- The protocol choice of 0260 is a new driver component, `protocol/selector`, at position 5, which depends on
  `mcp/server` and `bridge/server`. It reads the first request and hands the process to one of them. `cmd/landline-mcp`
  only wires it.

The move changes no behavior that a harness or the switchboard can see. Each new component gets a contract, and the
change to `architecture.yaml` goes through its gate.

### Queue commands stay in code

`wake/codex` becomes the queue command adapter for Codex. Its `Wake(target, text)` method is unchanged. The set of queue
commands is a list in code. A config file cannot name a command for Landline to run with a message as its argument.

### A plugin names its own session

A plugin reads its session id from the harness, and the bridge registers with it. The switchboard keeps the id as a
claim, as it keeps every attribute. There is no proof code, because the plugin runs inside the session it names. Codex
needs the proof because its MCP process can learn its thread only from the model.

### Setup installs the plugin from the binary

`landline setup opencode` and `landline setup pi` write the plugin file where the harness loads plugins. The plugin
sources are embedded in `landline` and are the only copy. Each plugin is TypeScript, because both harnesses load plugins
in TypeScript, and imports nothing outside the harness's own plugin API and the runtime it ships.

The plugin file follows the rules of
[0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md) for the skill:

- Its first line is `// managed by landline setup, build <version>`, where `<version>` is the version that
  `landline version` prints. Every build writes this exact form and recognizes it in a file from any build. A file with
  the line is managed. No plugin was shipped before this record, so there are no earlier copies to recognize by hash.
- `setup` replaces a managed file, whatever build wrote it. It keeps any other file at that path and says
  `kept <path>, which is not managed by landline setup`.
- `setup` never writes through a symlink. When the plugin file or its folder is a symbolic link, `setup` skips it and
  says `kept <path>, a link to <target>, which is yours`.
- `--remove` deletes the file only when it is managed, and says `kept <path>` otherwise.

`setup` writes into the plugin the absolute path of `landline-mcp` that it finds the way it does for an MCP config, and
warns about a Nix store path as it does today. The plugin starts that path. Only that line and the managed line differ
from the embedded source.

A plugin carries the bridge protocol version it was written for, and `landline-mcp` refuses one it does not speak, as
[0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md) says. A person who upgrades Landline and
does not run `setup` again learns this from the refusal.

## Consequences

- Adding a harness with a plugin API costs one small TypeScript file and a `setup` subcommand. The delivery core,
  authentication, and reconnects stay in Go, in one place.
- The rule that a delivery waits for the turn and never touches the input box is now written down. A harness offer that
  breaks it, such as a call that appends to the input box, is refused.
- The project gains TypeScript sources. Their tests run with the Node test runner, `node --test`, against a fake of each
  harness's plugin API, with no package dependencies. Node comes from the Nix dev shell. `docs/stack/README.md` gains a
  row for them, and `just check` runs those tests.
- `mcp/server` shrinks to the MCP front end. `delivery/runner`, `bridge/server`, and `protocol/selector` need contracts
  and entries in `architecture.yaml`, and `docs/architecture/components.md` gains their rows.
- `delivery-protocol.md` says what "delivered" means for each adapter shape, including a plugin.
- `docs/future/other-harnesses.md` keeps the Antigravity findings. Antigravity still has no `queue` path, so it can send
  and cannot receive.
- A person sees a turn they did not start whenever a message arrives. The marker says who sent it. Holding a message
  until the person releases it stays a future direction, under managed sessions in `docs/future/other-harnesses.md`.

## Alternatives considered

- **Write into the input box.** tmux `send-keys`, a paste, or a call that appends to the prompt. It works for any
  terminal harness, and it mixes with what the person is typing and can answer a permission prompt. Rejected, as 0030
  rejected it.
- **A queue command named in the config.** Any harness with a queue command would join with no build. It also lets a
  config file name a program that Landline runs with a message as its argument. Revisit when a third harness offers a
  queue command.
- **One MCP process per harness, written in that harness's language.** Each would carry its own authentication,
  reconnects, and reports. The bridge keeps that in one Go core and leaves the plugin as a pipe.
- **Steer the running turn.** Useful when one session directs another that it started. It changes what an agent does in
  the middle of a turn, which is more authority than a queued message has. It is a future direction in
  `docs/future/steering-a-running-turn.md`, and a record of its own when someone takes it on.
