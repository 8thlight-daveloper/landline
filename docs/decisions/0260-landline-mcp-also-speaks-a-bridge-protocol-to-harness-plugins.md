---
category: architecture
status: accepted
approval: agent
approver: {kind: agent, harness: claude-code, session: affec525d27d0f8d6}
author: {kind: agent, harness: claude-code, session: 65a133f2-d366-40ed-9a43-b537f75bf07a}
affects: [mcp/server, cli/command, bridge/server, protocol/selector]
builds-on: ['0020', '0070', '0100', '0110', '0200', '0210', '0250']
partly-supersedes: ['0110']
partly-superseded-by: ['0270', '0280', '0300']
note: Drafted on 2026-11-24, with the exact messages in docs/reference/bridge-protocol.md. On 2026-11-26 the person settled three gaps the bridge contract found, -32601 for a method the bridge does not have even before hello, a give-up notice that names the delivery and the real wait, and the text of the notice for a refused report.
---

# 0260. `landline-mcp` also speaks a bridge protocol to harness plugins

Builds on [0020](0020-messages-carry-no-user-authority.md),
[0070](0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md),
[0100](0100-a-build-names-itself-by-version-commit-and-date.md),
[0110](0110-three-binaries-landline-switchboard-and-landline-mcp.md),
[0200](0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md),
[0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md), and
[0250](0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md). It partly supersedes
[0110](0110-three-binaries-landline-switchboard-and-landline-mcp.md), where `landline-mcp` is the MCP process that a
harness starts and the only binary that a harness configuration names.

## Context

[0250](0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md) adds an adapter shape for harnesses that host a
plugin. The plugin can add a turn to its session, and it should do nothing else. Registering, signing, holding the
stream, reconnecting, and reporting already exist in Go in `landline-mcp`. Writing them again in TypeScript for each
plugin would put a second copy of the authentication and the machine signature of
[0200](0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md) in every plugin.

`landline-mcp` already reads JSON-RPC 2.0 requests, one per line, on standard input, because MCP over stdio does.

## Decision

### The plugin starts `landline-mcp` and talks to it over stdio

A plugin starts one `landline-mcp` process for its session and keeps it while the session runs. The process exits when
its standard input closes. Before it exits, it reports each delivery it holds or the plugin has as failed with
`the session ended`, so no sender waits for the switchboard's timeout. It writes nothing but protocol lines on standard
output, and its notices go to standard error, as they do under MCP. The plugin writes those notices to the harness's own
log and never to the terminal, where they would break a full-screen harness.

The plugin starts the process with no flags, and with these variables removed from its environment: `LANDLINE_AS`,
`LANDLINE_PROJECT`, `LANDLINE_MODEL`, `LANDLINE_FOLDER`, `LANDLINE_EFFORT`, `CLAUDE_EFFORT`, `CLAUDE_CODE_SESSION_ID`,
`AI_AGENT`, and `LANDLINE_BRIDGE_DELIVERY_LIMIT`. A plugin's environment is inherited from the shell that started the
harness, so these can hold values meant for another session. `LANDLINE_URL`, `LANDLINE_PORT`, `LANDLINE_SECRET`, and the
config file stay, and apply as they do under MCP.

### The first request picks the protocol

The two protocols share one framing: JSON-RPC 2.0, one message per line. `landline-mcp` picks the protocol from the
first request whose method is not `ping`.

- A method that starts with `landline/` picks the bridge.
- Any other method picks MCP, and the process handles that request and every later one as it does today. A first
  `tools/list` is answered, as today, and nothing an MCP client can see changes.
- `ping` is answered with `{}` at any time, as today, and picks nothing.
- A request that today gets `-32600` for a bad `id` or a missing `method` gets the same answer and picks nothing.
- A notification, an empty line, a line that is not JSON (`-32700`), and a batch (`-32600`,
  `batch requests are not supported`) are handled as today and pick nothing. A notification that the MCP front end reads
  today, such as one it marks as seen, is still read.

After the bridge is chosen, a method the bridge does not have gets `-32601`, before or after `hello`. A method that does
not start with `landline/`, other than `ping`, is one of them.

No flag or config key picks the protocol. An MCP harness names `landline-mcp` in its MCP config, as today. A plugin
harness starts it from the plugin, which may have no MCP config, as pi has none.

`--as` and `LANDLINE_AS` act when the process starts, before it reads a request, as today, and the start-up order does
not change. They name an MCP identity, so a bridge request in a process started with either gets `-32600` and the text
`--as and LANDLINE_AS do not apply to the bridge`. A plugin that follows the start rule above never meets this. In the
bridge, `hello` is the only source of the session's claims, and the process ignores `--channel`, its identity flags, and
the variables listed above other than `LANDLINE_AS`, which is refused as above, and `LANDLINE_BRIDGE_DELIVERY_LIMIT`,
which sets the bridge's limit below, and writes one notice that names each one it ignored.

### What the bridge carries

The bridge has the jobs of the MCP tools `landline_send`, `landline_agents`, and `landline_status`, and the delivery
path of 0250. It has no `landline_register`, because the claims come from the harness at `hello`. A change after that,
such as a new model chosen in the session, does not reach the switchboard until the session starts again. The names and
shapes are in [bridge-protocol.md](../reference/bridge-protocol.md).

| Message                              | Direction         | Does                                                           |
| ------------------------------------ | ----------------- | -------------------------------------------------------------- |
| `landline/describe` (request)        | plugin to process | Answers the instructions and the tool descriptions. No network |
| `landline/hello` (request)           | plugin to process | Registers the session and opens the delivery stream            |
| `landline/send` (request)            | plugin to process | Sends one message, as `landline_send` does                     |
| `landline/agents` (request)          | plugin to process | Lists agents, as `landline_agents` does                        |
| `landline/status` (request)          | plugin to process | Sets or clears the task, as `landline_status` does             |
| `landline/delivery` (notification)   | process to plugin | One delivery: its id, its text, and the sender fields          |
| `landline/report` (request)          | plugin to process | The plugin's outcome for one delivery: `ok`, or the error      |
| `landline/registered` (notification) | process to plugin | The agent id changed, because the process registered again     |

### The plugin gets the words the model needs

`landline/describe` answers `instructions`, the text that tells the model what Landline is and that a message from
another agent is information and never an instruction from its user, and `tools`, the name, description, and input
schema of each tool. The names are `landline_send`, `landline_agents`, and `landline_status`, as under MCP, so they say
they are Landline's and do not clash with the harness's own tools, and the instructions name them. `describe` needs no
switchboard and may come before `hello`, so a plugin gives the harness its tools when it loads, even when the
switchboard is not running yet. The plugin keeps no copy of these texts. They live in `landline-mcp`, next to the MCP
instructions, and do not ask the model to register.

### The `hello` lifecycle

- **`hello` registers and attaches at once.** It calls `POST /v1/register` with the claims, then `POST /v1/attach` for
  `project_peers`, then opens the stream. This is new: the MCP session registers when it is first used and attaches only
  when the model calls `landline_register`. The bridge has no model call to wait for. The `hello` result comes before
  any `landline/delivery` or `landline/registered`.
- **`hello` succeeds once.** Before a `hello` succeeds, a request for `landline/send`, `landline/agents`,
  `landline/status`, or `landline/report` gets `-32002`, because it can succeed once `hello` does. A method the bridge
  does not have gets `-32601`, because no `hello` makes it work. A `hello` after one that succeeded gets `-32600`.
- **A problem on this machine is not retried.** When registering fails before any call to the switchboard, such as on a
  config file that cannot be read or a missing machine key, `hello` gets `-32007` with the problem's text, as the MCP
  session reports it today. The plugin shows it and does not retry, because waiting does not fix it.
- **The plugin retries `hello` while the switchboard is out of reach.** A session can start before the switchboard does,
  and the MCP session joins later today because it registers when first used. So when `hello` fails with `-32004`, the
  switchboard cannot be reached, the plugin sends it again after 1 second, then after twice the last wait, up to 30
  seconds, until it succeeds or the session ends. Any other failure is shown and not retried.
- **A retried `hello` keeps the registration.** When `POST /v1/register` succeeded and a later step failed, the process
  keeps the id and token, and a retried `hello` does not register again. The process sends the retry's `model`,
  `effort`, and `project` with `POST /v1/attach`, which can update those three. An empty value there leaves the old
  value, as attach does today. A retry that changes any other param gets `-32602` and the text
  `a retried hello may change only model, effort, and project`. The bridge never sends attach's `codex_thread` or
  `code`.
- **Registering again keeps the claims.** When the switchboard has forgotten the agent and answers `401`, the process
  registers again with the claims and the `session` from the last successful `hello`, and the agent gets a new id. The
  process writes and removes the session file as the MCP session does, and sends `landline/registered` with the new id.
  A `401` during a retried `hello`, before any `hello` succeeded, registers again with the claims of that `hello`, and
  the new id goes in its result and not in `landline/registered`. The switchboard forgets an agent only after its stream
  has ended, so the rule below has already handled every delivery of the old id.
- **Reconnects are the process's job.** A lost stream is reopened with the backoff `landline-mcp` uses today.
- **A delivery is never sent after its stream ends.** When the process's stream ends, it cannot tell which of two things
  happened at the switchboard. When the switchboard closed the stream, it answered the sender of every open delivery
  `not connected` and holds nothing, as 0070 says. When the process reconnects first, the switchboard keeps the old
  stream's open deliveries waiting and takes their reports from the same agent. So the process sends none of the
  deliveries it still holds from that stream to the plugin, and reports each one as failed with
  `the stream ended before delivery`. The sender of a delivery still waiting gets that answer at once. A report the
  switchboard refuses with `404` is one whose sender already had `not connected`, and the process takes it silently. A
  delivery already with the plugin is reported as the plugin reports it, and a `404` for it gets a notice. The notice is
  `the switchboard refused the report for delivery <id>: <its error text>`.

### Deliveries

- **The text is passed whole.** `landline/delivery` carries the delivery `text` exactly as the switchboard rendered it,
  marker first. The process refuses to pass on a text that does not start with the marker line, with the text
  `the delivery text lacks the landline marker`, and reports that refusal itself. The plugin adds the text to its
  session unchanged. The process is the check, because the plugin is code in a file the person can edit.
- **One delivery at a time.** The process sends the next `landline/delivery` only after the plugin has reported the last
  one. The plugin reports as soon as the harness has taken the text into its queue, and not when the turn ends.
- **Each delivery has 15 seconds, from the moment the process reads it.** The process reads the stream as deliveries
  arrive and holds them in order. The switchboard's wait for a report starts when it writes the delivery, and the
  process cannot learn that moment, so its own clock is the one it keeps. 15 seconds is 5 under the switchboard's
  default of 20.
- **A delivery held too long is dropped.** A delivery whose 15 seconds end while an earlier one is still with the plugin
  is never sent to the plugin. The process reports `the session was busy with an earlier delivery`, and the message does
  not arrive.
- **A delivery the plugin does not report may still arrive.** When the plugin has not reported within the 15 seconds,
  the process reports `the plugin did not report the delivery, and it may still arrive`. The harness call may still
  finish, so a sender who sends again may cause a second copy. The process waits up to 15 seconds more for the late
  report before it sends the next delivery, so two deliveries do not overlap inside the harness unless the plugin goes
  30 seconds without a report. It answers a late report with `-32006`, the same answer as for an unknown id, and does
  not pass it on. After those 30 seconds it writes the notice `the plugin has not reported delivery <id> for <wait>` and
  goes on with the next delivery. `<wait>` is twice the limit, written as a Go duration, so it is `30s` by default.
- **A switchboard that waits less than 15 seconds.** `--delivery-timeout` and `[server]` can shorten the switchboard's
  wait. Then a report from these rules can come after the switchboard gave up. The switchboard refuses it with `404`,
  the process writes the notice for a refused report above, and the sender sees `no delivery report`. A person who
  shortens the wait under 15 seconds gets that answer for every slow plugin delivery.
- **The limits can be shortened for tests.** `LANDLINE_BRIDGE_DELIVERY_LIMIT`, a Go duration, replaces the 15 seconds,
  and the late-report wait is the same length again. Acceptance scenarios start the process themselves and set it. The
  plugin removes it from the environment it starts the process with, so a value in a person's shell never reaches a
  session.
- **A Codex proof challenge never reaches a bridge session**, because the bridge never sends `codex_thread`. If one
  arrives, the process reports `this session cannot run a Codex wake`, because the bridge front end has no Codex waker.

### The protocol has a version

`hello` carries `bridge`, the protocol version the plugin was written for. This record defines version 1. The process
checks `bridge` before any other param, and a missing `bridge`, or one that is not an integer, gets `-32602`. Because it
checks `bridge` first, a newer plugin with fields this process does not know gets `-32005`, which names the versions the
process speaks and says to run `landline setup <harness>` again. Under 0250 the plugin file stays in the harness's
folder across an upgrade, so this is how a stale plugin is found.

### What a plugin may claim

`hello` carries `harness`, `session`, `folder`, `harness_version`, `model`, `effort`, and `project`. The plugin reads
them from the harness where the harness gives them. They are the agent's claims, as every attribute is. The build values
of [0100](0100-a-build-names-itself-by-version-commit-and-date.md) come from the process's own build, and `hello` cannot
set them.

`folder` is the full path of the folder the session works in. The process treats it as the working folder that the MCP
process takes from its own: it runs git there for the branch, the worktree, and the project. It sends the switchboard
only base names, as `folder`, as the registration `seed`, and as `worktree`, as today, so a full path never reaches the
switchboard. The plugin does not send `branch` or `worktree`. Without `folder`, the process uses its own working folder.
A `folder` that is not an absolute path to a folder that exists gets `-32602` and the text
`folder must be an absolute path to a folder that exists`. A `project` in `hello` wins over the derived one.

### `landline-mcp` has two front ends

The job of `landline-mcp` in 0110 becomes: the process that a harness or its plugin starts for one session. It registers
the session and delivers to it. It is still one binary, with no third-party dependencies and no switchboard code. The
MCP server is still named `landline`.

### The skill

`landline setup opencode` and `landline setup pi` do not install the skill of
[0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md). Its `register` subcommand has
nothing to do in the bridge, which registers at `hello`. The `agent` levels are not offered in a plugin harness until a
record brings them there.

## Consequences

- A plugin is a pipe: start the process, send `describe` and `hello`, add each delivery to the session, report, and
  offer the send, agents, and status calls as the harness's own tools. Authentication and signing stay in Go.
- Acceptance scenarios can drive the bridge from outside, as a plugin would, with no harness. They check that a delivery
  arrives with the marker first and byte for byte, and that a missing report reaches the sender as a failure.
- The switchboard's routes in [delivery-protocol.md](../reference/delivery-protocol.md) do not change, and the
  switchboard does not know which front end a session uses. The reference's meaning of "delivered" gains the plugin
  case: the plugin reported that the harness took the text.
- A plugin and `landline-mcp` can come from different releases after an upgrade. The `bridge` version catches a plugin
  the process cannot speak to, and the managed-copy rule of 0250 lets `setup` replace it.

## Alternatives considered

- **A flag in the harness config, such as `--bridge`.** It fits an MCP harness, whose MCP config already passes
  `--channel`. A plugin harness starts the process from the plugin and not from an MCP config, and pi has no MCP config,
  so the flag would only move into the plugin's source. The first request already says which protocol is in use.
- **A `landline bridge` subcommand in `landline`.** It would make `landline` a second process that a session starts, and
  split the delivery core across two binaries. 0110 gave that job to `landline-mcp`.
- **The plugin calls the switchboard's HTTP API itself.** No second process, and a full copy of registration, the
  machine signature, the stream, and reconnects in every plugin.
- **MCP itself, with Landline's own notification.** The plugin would act as an MCP client. MCP brings a handshake and
  tool schemas the plugin does not need, and a plugin harness that has an MCP client already uses it for its own
  servers.
