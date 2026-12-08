# Components

The components in [architecture.yaml](../../architecture.yaml), with their position and kind. A core component is pure.
A driver does input and output.

| Component           | Position | Kind   | Does                                                                                                                                                                                                                                                                      |
| ------------------- | -------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `agent/registry`    | 1        | core   | Registers agents and looks one up by exact id                                                                                                                                                                                                                             |
| `message/router`    | 1        | core   | Checks a send request, stamps the sender, and chooses the recipients                                                                                                                                                                                                      |
| `machine/registry`  | 1        | core   | Holds invites and machines as values, counts failed redeems, and checks a machine's signed request against a given time                                                                                                                                                   |
| `log/store`         | 2        | driver | Appends envelopes to a file and reads them back                                                                                                                                                                                                                           |
| `wake/codex`        | 2        | driver | Queues a turn into a Codex session with `codex queue`                                                                                                                                                                                                                     |
| `wake/opencode`     | 2        | driver | Queues a turn into an opencode session with `opencode api`, and reads and writes no file                                                                                                                                                                                  |
| `client/http`       | 2        | driver | Calls the server's HTTP API                                                                                                                                                                                                                                               |
| `http/server`       | 3        | driver | Serves the HTTP API, holds agents, tokens, and observers in memory, and joins the core components to the store                                                                                                                                                            |
| `cli/command`       | 3        | driver | The commands of `landline` except `agents`, `navigate`, and `selection`: setup, claude, server, register, send, log, join, and the session that registers the agent. `up` makes a pipe for the server, and the server's entry point writes one byte to it when it listens |
| `agent/viewer`      | 3        | driver | The screen packages of the `tui/` module. Show the agent list on a terminal, and the navigator that holds a local selection. Read the server, and write only the navigators folder and its missing parents, a lock file, and a socket                                     |
| `menubar/viewer`    | 3        | driver | The packages of the `menubar/` module. Show the agents in a macOS menu bar item, and run `landline` for server and setup                                                                                                                                                  |
| `delivery/runner`   | 3        | driver | Holds the delivery stream, reconnects with backoff, and hands each delivery with its read time to the front end's handler                                                                                                                                                 |
| `mcp/server`        | 4        | driver | Serves the register, agents, and send tools over MCP, and delivers through a channel event or `wake/codex`                                                                                                                                                                |
| `bridge/server`     | 4        | driver | Speaks the bridge protocol with a harness plugin, maps its requests to the session, and sends it deliveries one at a time                                                                                                                                                 |
| `protocol/selector` | 5        | driver | Reads the first request of `landline-mcp` that is not `ping` and hands the process to `mcp/server` or `bridge/server`                                                                                                                                                     |

`agent/viewer` is the one component outside `internal/`. It is the set of screen packages under `tui/internal/`, in the
`tui/` Go module. They hold their own small copies of the server's JSON types and import no root package and no other
component. They read the server over HTTP with an observer token and read `$HOME/.config/landline/config.toml` for its
host, port, secret, and machine name, and skip every key of its `[server]` table. They read the old `config.json` when
there is no `config.toml`. They read `$HOME/.config/landline/machine.key` to sign a registration, as
[0200](../decisions/0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md) says. They
write the terminal and standard output. The navigator and its query command
([0340](../decisions/0340-a-local-navigator-selects-an-agent-and-a-command-reports-the-selection.md)) also use
`$HOME/.local/share/landline/navigators/`: `navigate` creates the folder and its missing parents `$HOME/.local/`,
`$HOME/.local/share/`, and `$HOME/.local/share/landline/` with mode `0700`, creates a lock file and a socket there,
removes a stale socket that it owns under the lock, and removes its own socket at exit. `selection` reads the folder and
connects to the socket, and deletes nothing. They write no other file.

`menubar/viewer` is the set of packages of the `menubar/` Go module, outside `internal/`, built on macOS only
([0140](../decisions/0140-a-macos-menu-bar-item-shows-agents-runs-the-switchboard-and-sets-up-harnesses.md)). Like
`agent/viewer` it holds its own copies of the server's JSON types and imports no root package and no other component. It
reads the server over HTTP with an observer token, including `GET /v1/build`, and reads
`$HOME/.config/landline/config.toml` for the host, port, secret, and machine name, and skips every key of its `[server]`
table. It reads the old `config.json` when there is no `config.toml`. It reads `$HOME/.config/landline/machine.key` to
sign a registration. It tests whether the host is this machine's, and runs
`landline server up|down|restart|rotate-secret` and `landline setup claude|codex [--remove]` as child processes, and
asks the login shell once for its `PATH`. It tests whether `$HOME/.local/share/landline/server.out` is a file, and asks
macOS to open it in Console for the `Open Log` item
([0230](../decisions/0230-the-person-learns-why-a-signed-request-was-refused.md)). It writes the menu bar, the About
panel, the clipboard, and macOS notifications, and no files.

Two files hold the machine keys of
[0200](../decisions/0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md).
`http/server` keeps `machines.json` at `$HOME/.local/share/landline/machines.json`, in the data directory, whatever the
log path
([0220](../decisions/0220-the-switchboard-reads-its-settings-from-the-config-and-keeps-machines-json-in-the-data-directory.md)).
It reads the file when it starts and writes it after a redeem or a revoke. When that file does not exist at start and a
`machines.json` exists in the folder of the log path in use, it reads the old file and writes its entries to the new
path before it listens. It never writes, renames, or deletes the old file. Before it reads `machines.json`, it creates
`$HOME/.local/share/landline/server.lock` and holds an exclusive lock on it until it exits. `cmd/landline-server` passes
both paths in. `cli/command` writes `$HOME/.config/landline/machine.key` on `landline server join --code`, and reads it
to sign a registration and to refuse `join` without a code while a key is saved. `mcp/server`, `delivery/runner`, and
`protocol/selector` read no file. `bridge/server` reads the file system only to check that a `hello` folder exists, and
writes no file. `cmd/landline-mcp` signs through `cli/command`, which reads the key. `agent/viewer` and `menubar/viewer`
read the key with their own copies of the reader. `client/http`, `machine/registry`, and `wake/opencode` read and write
no file. `wake/opencode` runs `opencode api`.

`http/server` also writes to standard error, through `Config.Refusals`, one line for each signed request it refuses for
one of the six reasons and one count line at the end of a minute with refusals not logged
([0230](../decisions/0230-the-person-learns-why-a-signed-request-was-refused.md)). The server binary gives it standard
error, so the lines land in `server.out`. It arms a timer through `Config.AfterFunc` for the count line, and reads and
writes no file for it.

`$HOME/.config/landline/config.toml` holds the server's settings in a `[server]` table
([0220](../decisions/0220-the-switchboard-reads-its-settings-from-the-config-and-keeps-machines-json-in-the-data-directory.md)).
`cmd/landline-server` reads the file when it starts, with the reader of `cli/command`: the top-level keys for the
address and the secret, and `[server]` for the log path and the timings. On `SIGHUP` it reads the top-level `secret`
again, and nothing else
([0240](../decisions/0240-rotate-secret-reloads-the-running-switchboard-instead-of-restarting-it.md)). It writes no part
of the file. `cli/command` reads `[server]` for `landline server up`, `restart`, and `rotate-secret`, so that an error
in the table stops them before they change anything and so that they print a line for each flag that differs from the
table. They pass on the flags a person gave and the saved address, and never a value from the table. Its writer keeps
the `[server]` table and adds a missing top-level key before the first table line. `cli/command` reads `server.out` only
to show the output when the start fails, and not to find the log path or to learn that the server listens.

The entry points are not components and are outside the dependency graph, so they may import any component.
`cmd/landline-server` serves the server, and `cmd/landline-mcp` serves the MCP process and holds no server code.
`tui/main.go` builds `landline`. It handles `agents`, `navigate`, and `selection` itself with the client and view model
of `agent/viewer`, converts each row to the root model's type for the attribute text, and hands every other command to
`cli/command`. It is the only file of the `tui/` module that imports root packages. The server takes its store as an
interface, and `mcp/server` takes its Codex waker as one, so the wiring in the entry points is what joins them.
`delivery/runner`, `bridge/server`, and `protocol/selector` come from
[0250](../decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md) and are built. `cmd/landline-mcp`
reads its first request through `protocol/selector` and wires the two front ends: `mcp/server`, and `bridge/server` with
a `delivery/runner` that holds the delivery stream for the bridge's session.
