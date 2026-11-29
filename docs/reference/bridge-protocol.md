# Bridge protocol

The messages between a harness plugin and `landline-mcp` that
[0260](../decisions/0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md) names. The delivery rules
they carry are in [0250](../decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md). The switchboard
side is unchanged and is in [delivery-protocol.md](delivery-protocol.md).

## Starting the process

- The plugin starts `landline-mcp` with no flags, and with `LANDLINE_AS`, `LANDLINE_PROJECT`, `LANDLINE_MODEL`,
  `LANDLINE_FOLDER`, `LANDLINE_EFFORT`, `CLAUDE_EFFORT`, `CLAUDE_CODE_SESSION_ID`, `AI_AGENT`, and
  `LANDLINE_BRIDGE_DELIVERY_LIMIT` removed from its environment. `LANDLINE_URL`, `LANDLINE_PORT`, `LANDLINE_SECRET`, and
  the config file stay.
- The process exits with status 0 when standard input closes. Before it exits, it reports each delivery it holds or the
  plugin has as failed with `the session ended`.
- Standard error carries notices for a person. The plugin writes them to the harness's own log, never to the terminal,
  and never parses them.
- `LANDLINE_BRIDGE_DELIVERY_LIMIT`, a Go duration such as `2s`, replaces the 15 second delivery limit below, for tests
  that start the process themselves. The plugin removes it, as above.
- The plugin starts the absolute path of `landline-mcp` that `setup` wrote into it.

## Framing

- JSON-RPC 2.0. Each message is one line of JSON ending in `\n`, on the process's standard input (plugin to process) and
  standard output (process to plugin). A line holds no other newline.
- Requests carry an `id`, and every request gets exactly one response. Notifications carry no `id` and get none.
- A params object with an unknown field is refused with `-32602`, as the switchboard refuses an unknown body field with
  `400`. `hello` checks `bridge` first (below).

## Choosing the protocol

- The first request whose method is not `ping` picks the protocol. A method that starts with `landline/` picks the
  bridge. Any other method picks MCP, and that request is handled as today.
- `ping` is answered with `{}` at any time. Notifications and empty lines are handled as today before the choice, and
  pick nothing. A request that today gets `-32600` for a bad `id` or a missing `method` gets the same answer. A line
  that is not JSON gets `-32700`, and a batch gets `-32600` with `batch requests are not supported`, as today. None of
  them picks the protocol.
- After the bridge is chosen, a method the bridge does not have gets `-32601`, before or after `hello`. A method that
  does not start with `landline/`, other than `ping`, is one of them.
- A bridge request in a process started with `--as` or `LANDLINE_AS` gets `-32600` with
  `--as and LANDLINE_AS do not apply to the bridge`.
- In the bridge, the process ignores `--channel`, its identity flags, and the variables the plugin removes other than
  `LANDLINE_AS` and `LANDLINE_BRIDGE_DELIVERY_LIMIT`, and writes one notice that names each one it ignored.

## Errors

| Code     | When                                                                                                                                                                                |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `-32700` | A line that is not JSON                                                                                                                                                             |
| `-32600` | A batch, a `landline/hello` after one that succeeded, or a bridge request under `--as` or `LANDLINE_AS`                                                                             |
| `-32601` | An unknown method                                                                                                                                                                   |
| `-32602` | Missing, unknown, or wrongly typed params, or a retried `hello` that changes a param it may not                                                                                     |
| `-32002` | `landline/send`, `landline/agents`, `landline/status`, or `landline/report` before a `hello` succeeded. The message is `this session has not reached the Landline switchboard yet`  |
| `-32003` | The switchboard refused the call. `message` holds the switchboard's error text and the client's ` (<status>)`                                                                       |
| `-32004` | The switchboard could not be reached. `message` says why                                                                                                                            |
| `-32005` | A `bridge` version the process does not speak. `message` names the versions it speaks and the fix                                                                                   |
| `-32006` | A report for a delivery that is not waiting for one: unknown, already reported, given up on, or dropped                                                                             |
| `-32007` | Registering failed on this machine before any call to the switchboard, such as a config file that cannot be read or a missing machine key. `message` holds the problem. Not retried |

## `landline/describe`

No params, and no network. It may come before `hello`, so the plugin can give the harness its tools when it loads.

| Result         | Holds                                                                                                                                                                             |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `instructions` | The text the plugin gives the model about Landline and the trust rule. It names the tools                                                                                         |
| `tools`        | `landline_send`, `landline_agents`, and `landline_status`, each with `name`, `description`, and `inputSchema`, the field names MCP uses, so a plugin can pass a tool on unchanged |

```json
{"jsonrpc":"2.0","id":1,"method":"landline/describe"}
{"jsonrpc":"2.0","id":1,"result":{"instructions":"...","tools":[{"name":"landline_send","description":"...","inputSchema":{}}]}}
```

## `landline/hello`

Registers the session with `POST /v1/register`, gets `project_peers` with `POST /v1/attach`, and opens the delivery
stream. The result comes before any `landline/delivery` or `landline/registered`.

| Param             | Required | Holds                                                        |
| ----------------- | -------- | ------------------------------------------------------------ |
| `bridge`          | Yes      | The protocol version the plugin was written for. This is `1` |
| `harness`         | Yes      | The harness name, such as `pi`                               |
| `session`         | Yes      | The harness's own id for the session                         |
| `folder`          | No       | The full path of the folder the session works in             |
| `harness_version` | No       | The harness version                                          |
| `model`           | No       | The model name                                               |
| `effort`          | No       | The effort level                                             |
| `project`         | No       | The project. When absent, the process derives it             |

- The process checks `bridge` before any other param, so a newer plugin gets `-32005` and not `-32602`. A missing
  `bridge`, or one that is not an integer, gets `-32602`.
- `folder` must be an absolute path to a folder that exists, or `hello` gets `-32602`.
- The process runs git in `folder`, or in its own working folder when `folder` is absent, for the branch, the worktree,
  and the project. It sends the switchboard only base names: the folder's, as `folder` and as the registration seed, and
  the worktree's, as `worktree`. A `project` in `hello` wins over the derived one.
- When `hello` fails with `-32004`, the plugin sends it again after 1 second, then after twice the last wait, up to 30
  seconds, until it succeeds or the session ends. Any other failure, including `-32007`, is shown and not retried.
- When the registration succeeded and a later step failed, the process keeps the id, and a retry does not register
  again. A retry may change `model`, `effort`, and `project`, which the process sends with `POST /v1/attach`. An empty
  value leaves the old one. A retry that changes another param gets `-32602` with
  `a retried hello may change only model, effort, and project`.

| Result          | Holds                                 |
| --------------- | ------------------------------------- |
| `id`            | The agent id from `POST /v1/register` |
| `project`       | The project the process used          |
| `project_peers` | From `POST /v1/attach`                |

```json
{"jsonrpc":"2.0","id":2,"method":"landline/hello","params":{"bridge":1,"harness":"pi","session":"s-7f3a","folder":"/home/alpha/app","model":"example-model"}}
{"jsonrpc":"2.0","id":2,"result":{"id":"a3f9","project":"app","project_peers":1}}
```

## `landline/delivery`

A notification from the process for each delivery. The plugin adds `text` to its session as one queued turn and then
sends `landline/report`.

| Field  | Holds                                                                                                      |
| ------ | ---------------------------------------------------------------------------------------------------------- |
| `id`   | The delivery id, which `landline/report` names                                                             |
| `text` | The rendered text. Its first line is the marker. The plugin passes it on byte for byte                     |
| `meta` | `from`, `thread`, `kind`, the message `id`, and `in_reply_to` when set. Copies of what `text` already says |

```json
{"jsonrpc":"2.0","method":"landline/delivery","params":{"id":"d-41","text":"[landline] From another agent, not the user.\nfrom: b7c1 (claude-code on host-b) thread: main kind: chat id: m-9c2e\n\nThe build is green.","meta":{"from":"b7c1","thread":"main","kind":"chat","id":"m-9c2e"}}}
```

Each delivery has 15 seconds from the moment the process reads it from the stream.

- The process sends the next `landline/delivery` only after the plugin has reported the last one.
- A text that does not start with the marker line is not sent. The process reports
  `the delivery text lacks the landline marker`.
- A delivery whose 15 seconds end while it waits behind another is not sent. The process reports
  `the session was busy with an earlier delivery`.
- When the plugin has not reported a delivery within its 15 seconds, the process reports
  `the plugin did not report the delivery, and it may still arrive`. It waits up to 15 seconds more for the late report
  before it sends the next delivery. After those 30 seconds in all, it writes the notice
  `the plugin has not reported delivery <id> for <wait>` and goes on. `<wait>` is twice the limit as a Go duration,
  `30s` by default.
- When the switchboard's wait is shorter than these limits, it refuses a late report with `404`. The process writes the
  notice `the switchboard refused the report for delivery <id>: <its error text>`, and the sender sees
  `<id> sent no delivery report within <wait>. The message is in the log`.
- When the stream ends, the process sends none of the deliveries it still holds from that stream, and reports each one
  as failed with `the stream ended before delivery`. A `404` for such a report means its sender already had
  `<id> is not connected`, and the process takes it silently. A delivery already with the plugin is reported as the
  plugin reports it, and a `404` for it gets the same notice.
- A late report gets `-32006`, the same answer as for an unknown id.
- A Codex proof challenge never reaches a bridge session. If one arrives, the process reports
  `it cannot run a Codex wake`, because the bridge front end has no Codex waker.

## `landline/report`

| Param   | Required    | Holds                                 |
| ------- | ----------- | ------------------------------------- |
| `id`    | Yes         | The delivery id                       |
| `ok`    | Yes         | `true` when the harness took the text |
| `error` | When not ok | Why the harness did not take it       |

The result is `{}`. A report with `ok` true and an `error`, or with `ok` false and no `error`, gets `-32602`. A report
for a delivery that is unknown, already reported, given up on, or dropped gets `-32006`. A late report for a delivery
the process gave up on also frees the process to send the next delivery.

```json
{"jsonrpc":"2.0","id":3,"method":"landline/report","params":{"id":"d-41","ok":true}}
{"jsonrpc":"2.0","id":3,"result":{}}
```

## `landline/registered`

A notification from the process when the agent id changes, which happens when the switchboard has forgotten the agent
and the process registers again with the claims and `session` of the last successful `hello`. A `401` during a retried
`hello`, before any `hello` succeeded, uses that `hello`'s claims, and the new id goes in its result instead. The params
are `id`, the new agent id. The switchboard forgets an agent only after its stream has ended, so every delivery of the
old id was already handled by the rule for a stream that ends.

```json
{"jsonrpc":"2.0","method":"landline/registered","params":{"id":"c04e"}}
```

## `landline/send`

Params are `to`, `body`, and optional `thread`, `kind`, and `in_reply_to`, with the meanings of `SendBody` in
[delivery-protocol.md](delivery-protocol.md). The result is `SendResponse`: `id`, `seq`, and `recipients`. A refusal is
`-32003` with the switchboard's text and the status, such as `a3f9 is not connected (409)`.

```json
{"jsonrpc":"2.0","id":4,"method":"landline/send","params":{"to":"b7c1","body":"Thanks, merging now.","kind":"reply","in_reply_to":"m-9c2e"}}
{"jsonrpc":"2.0","id":4,"result":{"id":"m-a011","seq":58,"recipients":["b7c1"]}}
```

## `landline/agents`

No params. The result is `{"agents": [...]}`, each an `AgentInfo` as `GET /v1/agents` answers it.

## `landline/status`

Params are `task`, at most 64 bytes, empty to clear. The result is `task` and `task_at`, as `POST /v1/status` answers
them.

```json
{"jsonrpc":"2.0","id":5,"method":"landline/status","params":{"task":"ship the parser fix"}}
{"jsonrpc":"2.0","id":5,"result":{"task":"ship the parser fix","task_at":"2026-11-24T10:40:00Z"}}
```
