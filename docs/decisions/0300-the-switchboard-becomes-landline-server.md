---
category: architecture
status: accepted
approval: agent
approver: {kind: agent, harness: claude-code, session: a0dea7d2ceac065a8}
author: {kind: agent, harness: claude-code, session: 545123cc-3169-43f5-8849-5f969ce96099}
builds-on: ['0110']
partly-supersedes: ['0110', '0140', '0170', '0190', '0200', '0220', '0230', '0240', '0260', '0280', '0290']
note: Drafted on 2026-11-30 from the person's choice to rename the program everywhere and keep no compatibility, because only one machine runs it. Three fresh reviewers read it. The person accepted it as agent approved after the third review's findings were fixed, and confirmed its stored-format and service consequences.
---

# 0300. The switchboard becomes `landline-server`

Builds on [0110](0110-three-binaries-landline-switchboard-and-landline-mcp.md), which named the program that holds the
agent list and routes messages `landline-switchboard`. It partly supersedes 0110 and every record that pins a name or a
text with the word "switchboard" in it:
[0140](0140-a-macos-menu-bar-item-shows-agents-runs-the-switchboard-and-sets-up-harnesses.md),
[0170](0170-a-person-rotates-the-switchboard-secret-with-one-command-or-one-menu-item.md),
[0190](0190-one-toml-config-names-the-switchboard-by-host-and-port.md),
[0200](0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md),
[0220](0220-the-switchboard-reads-its-settings-from-the-config-and-keeps-machines-json-in-the-data-directory.md),
[0230](0230-the-person-learns-why-a-signed-request-was-refused.md),
[0240](0240-rotate-secret-reloads-the-running-switchboard-instead-of-restarting-it.md),
[0260](0260-landline-mcp-also-speaks-a-bridge-protocol-to-harness-plugins.md),
[0280](0280-a-failed-send-names-the-recipient-and-says-what-fixes-it.md), and
[0290](0290-server-up-learns-that-the-switchboard-listens-from-a-pipe-and-not-from-its-output.md). In each, only the
names and the word change. What each of them decides stays.

## Context

The command line already says server:
`landline server up|down|restart|status|install|join|log|invite|machines|revoke|rotate-secret`, and the config section
is `[server]` ([0190](0190-one-toml-config-names-the-switchboard-by-host-and-port.md)). Only the program, its files, its
service, its component id, and the text a person reads say switchboard. A person who types `landline server up` and
reads `Switchboard unreachable` has to know the two words mean one thing.

The name Switchboard now belongs to a separate project, an agentic IDE. With both on one machine, "the switchboard is
down" no longer says which one.

The program runs on one machine, its author's, and nobody else has installed it. 0110 kept no compatibility with the old
names for the same reason.

## Decision

**The program is `landline-server`, and prose calls it "the server".** Every name, text, and identifier in the table
changes. Records before this one keep "switchboard" as history, as 0110 kept "hub".

| What                          | Before                                                   | After                                              |
| ----------------------------- | -------------------------------------------------------- | -------------------------------------------------- |
| Binary and entry point        | `landline-switchboard`, `cmd/landline-switchboard`       | `landline-server`, `cmd/landline-server`           |
| Lock, pid, and output files   | `switchboard.lock`, `switchboard.pid`, `switchboard.out` | `server.lock`, `server.pid`, `server.out`          |
| launchd label                 | `dev.landline.switchboard`                               | `dev.landline.server`                              |
| systemd unit                  | `landline-switchboard.service`                           | `landline-server.service`                          |
| Component id and folder       | `switchboard/server`, `internal/switchboard/server`      | `http/server`, `internal/http/server`              |
| Line prefix on standard error | `landline-switchboard: `                                 | `landline-server: `                                |
| Version line                  | `landline-switchboard <version> ...`                     | `landline-server <version> ...`                    |
| Menu bar submenu              | `Switchboard`                                            | `Server`                                           |
| systemd description           | `Description=Landline switchboard, a shared line ...`    | `Description=Landline server, a shared line ...`   |
| launchd plist                 | `~/Library/LaunchAgents/dev.landline.switchboard.plist`  | `~/Library/LaunchAgents/dev.landline.server.plist` |

The files stay in the data folder, `~/.local/share/landline/`, with the modes the earlier records set.

**Every text that a person reads changes the word the same way.** In a menu line, an error, a refusal, a log line, a
confirmation, a plugin's text, and the usage text, "switchboard" becomes "server" and "Switchboard" becomes "Server". So
`Switchboard unreachable` becomes `Server unreachable`, `Switchboard <version> (<short commit>)` becomes
`Server <version> (<short commit>)`, `Switchboard (build unknown)` becomes `Server (build unknown)`,
`Remote switchboard at <address>` becomes `Remote server at <address>`, `No switchboard credential` becomes
`No server credential`, and `the switchboard secret` becomes `the server secret`. The rest of each text keeps its words,
its order, and its exit code. The rule swaps only the word "switchboard". It never rewrites a text that already says
server, such as `landline server up`, the `[server]` section, "MCP server", or "bridge server", and in Landline's own
text "the server" always means `landline-server`. A label passed as an argument, such as the menu bar's build line
label, changes where it is passed. `docs/reference/menubar-menu-text.md`, `docs/reference/bridge-protocol.md`, and the
other reference docs change in the same way. A harness plugin that Landline installed keeps its old text until
`landline setup` installs it again.

**The component is `http/server`.** It serves Landline's HTTP API, as `mcp/server` serves MCP and `bridge/server` serves
the bridge protocol. "http" names the protocol it serves and nothing more. The component also holds the lock, the pid
file, and the readiness pipe, as `switchboard/server` does today. `message/router` already routes messages, so the id
names the protocol, by the naming rule of `.agents/rules/regenerative.md`. `client/http` keeps its id, which puts the
protocol in the role position. That id is older than this record, and renaming it is not part of this one. The position
and dependencies of `http/server` in `architecture.yaml` do not change.

**No compatibility with the old names.** Nothing reads the old files, finds the old process name, or removes the old
service. A machine that ran the old server is cleaned up once by its owner, as the consequences say.

**The repository drops the word, with five exceptions.** Identifiers, exported names included, file names, test names
and helpers, the `justfile`, the flake, the READMEs, `docs/stack/`, `docs/architecture/`, `docs/reference/`,
`docs/future/`, `acceptance/`, `contracts/`, the `tui` and `menubar` modules, and the unreleased entries in
`CHANGELOG.md` say "server" where they say "switchboard" today. After the change, a search of the whole tree for
"switchboard" finds only these:

- the records in `docs/decisions/`, which are history, and their file names, which stay;
- the released entries in `CHANGELOG.md`, and this record's own entry, which names the old files and service in the
  cleanup steps;
- the files under `acceptance/testdata/legacy-skill/`, which hold the text of skills that earlier builds installed.
  `acceptance/setup_remove_test.go` reads them to check that setup still recognizes those skills, as
  [0210](0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md) requires, so the files stay
  as they are;
- the file names `docs/future/switchboard-state-in-sqlite.md`,
  `docs/future/switchboard-readiness-without-reading-its-output.md`, and
  `docs/future/more-than-one-switchboard-on-a-machine.md`, which older records link to. Their text changes and their
  names stay.

A link to an excepted file keeps its target path, so a link from the README to
`docs/decisions/0110-three-binaries-landline-switchboard-and-landline-mcp.md` still resolves. Only the link text
changes.

## Consequences

- The only machine that runs the server needs a one-time cleanup, in this order, and its owner confirms each step:

  1. Unload the old service first, because it restarts a stopped server. On macOS, run
     `launchctl bootout gui/<uid> ~/Library/LaunchAgents/dev.landline.switchboard.plist` and delete that plist. On
     Linux, run `systemctl --user disable --now landline-switchboard.service` and delete
     `~/.config/systemd/user/landline-switchboard.service`, then run `systemctl --user daemon-reload`.
  1. If a server still runs, stop it with `landline server down` from the old build, which still finds
     `switchboard.lock`. If the old build is gone, stop the process whose id is in `switchboard.pid`.
  1. Delete `switchboard.lock`, `switchboard.pid`, and `switchboard.out` from the data folder, and the old
     `landline-switchboard` binary from the install prefix.
  1. Run `just install`, then `landline server install`.

  The CHANGELOG entry lists these steps, and says that `go install .../cmd/landline-server@latest` works only from the
  release that holds this change. A machine that skips them can run two servers, and the second fails to bind the port.

- `architecture.yaml` renames `switchboard/server` to `http/server`, and the `drivers` list and the comments follow. The
  `affects` line of every record that names `switchboard/server` changes to `http/server` in the same commit, because
  the records check fails on an id that does not exist. Those records are 0010, 0020, 0030, 0040, 0050, 0060, 0070,
  0080, 0090, 0100, 0110, 0140, 0160, 0200, 0220, 0230, 0240, and 0280. That edit and the `partly-superseded-by` lines
  are the only edits to older records, and a person confirms the edits to records they approved.

- The protected units that change are `architecture.yaml`, the model folder `internal/model` (its error texts in
  `bridge.go` and `errors.go` say switchboard), `acceptance/` (including `acceptance/switchboard_start_test.go`, which
  is renamed, and the line prefix in `acceptance/testdata/readiness-standin/main.go`), and the contracts of
  `bridge/server`, `delivery/runner`, and `machine/registry`, which pin a text with the word. `switchboard/server` has
  no contract folder. A person authorizes these changes once, when the task is assigned. A coordinator session edits
  `architecture.yaml` and the model's texts, and a test author session edits the contracts and the acceptance tests.
  Neither is the builder or a reviewer. A fresh reviewer approves each unit, and `nix run .#approve` records its new
  hash. The builder never edits them.

- Unit tests outside the protected units, such as those in `internal/switchboard/server`, `internal/cli/command`, the
  `tui` and `menubar` modules, and the pi plugin's `landline.test.ts`, move and change with the code they test. The
  builder renames them and changes only the word, the paths, and the names in them. An expected string changes only by
  the word. `internal/switchboard/server` has no contract, so its tests do not judge a rebuild in the sense of
  `.agents/rules/regenerative.md`. The fresh reviewer of the build checks that the diff of each test is only the rename.

- `cmd/landline-mcp`, the `tui` and `menubar` modules, and the flake's package names follow the table.

## Alternatives considered

- **Rename only the binary.** It is the smallest change. The menu, the files, the service, and the errors would keep
  saying switchboard next to an IDE of that name.
- **Rename what a person reads and keep the file, service, and component names.** It touches no stored format. The
  person reads "server" while the files and services say "switchboard", and the mix lasts until another record.
- **Clean up the old service and files in `server install` and `server up`.** It protects machines that upgrade without
  reading the CHANGELOG. Only one machine runs the server, so the code would be removed again having helped no one.
- **Read both names for a while.** It is the most code and keeps the old word in the source.
- **`server/router` as the component id.** `message/router` already holds the routing, and `server/router` would say the
  server twice.
- **`landlined`.** It follows the daemon convention and breaks the `landline-<role>` pattern that 0110 kept for the same
  reason.
