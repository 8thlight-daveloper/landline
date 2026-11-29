# Menu bar menu text

The text that `landline-menubar menu --text` prints.
[0140](../decisions/0140-a-macos-menu-bar-item-shows-agents-runs-the-switchboard-and-sets-up-harnesses.md) adds the flag
so that a test can read the menu without a screen. The acceptance tests in `acceptance/menubar_test.go` pin this format
byte for byte. The screen and the text come from one menu model, so the screen shows the same items in the same order.

`landline-menubar menu --text` registers as an observer of kind `menubar`, polls once, prints the text to standard
output, and exits `0`. An unreachable switchboard is a state, so it exits `0` too. It prints nothing to standard error
when it succeeds, and never prints the secret or the observer token. Two runs against the same state print the same
bytes, because the text holds no time and no random value.

## Lines

| Line                    | Meaning                                                      |
| ----------------------- | ------------------------------------------------------------ |
| `icon: jack`            | Reachable, and no agent is connected                         |
| `icon: jack N`          | Reachable, and `N` agents are connected. `N` is at least 1   |
| `icon: jack dimmed`     | The switchboard is unreachable                               |
| `<title>`               | A menu item that is enabled                                  |
| `<title> (disabled)`    | A menu item that is disabled                                 |
| `---`                   | A separator                                                  |
| two spaces, then a line | An item of the submenu whose title line comes just before it |

The first line is always the icon line. Every other line is one menu item, in menu order. A submenu's title line is
enabled and has no suffix. Its items follow it, indented two spaces more than the title. A separator inside a submenu is
indented the same way. Text from an agent or from the switchboard goes through the sanitising of the TUI, which turns
each control character, line separator, paragraph separator, and invisible formatting character into one space, so no
value adds a line to the text.

## The whole menu

```text
icon: <state>
<agent rows, or the unreachable line>
---                                  (only when there is at least one line above it)
Switchboard
  <first line> (disabled)
  ---
  Start
  Stop
  Restart
  Rotate secret…
  Open Log                             (only when the address is this machine's)
  ---
  <switchboard build line> (disabled)
Harnesses
  Set up Claude Code
  Remove from Claude Code
  Set up Codex
  Remove from Codex
---
<menubar build line> (disabled)
About Landline
Refresh
---
Quit
```

`Start`, `Stop`, `Restart`, `Rotate secret…`, and `Open Log` each end in ` (disabled)` when they are disabled.

## Agent rows

A reachable switchboard lists its agents in the order of the TUI: connected first, then the agents with a project before
those without, then by project, then by id. A row is a submenu.

```text
<shape> <project> <id>
  State: <state> (disabled)
  ID: <id> (disabled)
  Project: <project> (disabled)
  Task: <task> (disabled)
  Harness: <harness> (disabled)
  Host: <host> (disabled)
  Model: <model> (disabled)
  Effort: <effort> (disabled)
  Folder: <folder> (disabled)
  Branch: <branch> (disabled)
  Landline version: <landline version> (disabled)
  ---
  Copy id
```

- The title starts with the shape of the state and a space: `●` (U+25CF) for a connected agent and `○` (U+25CB) for an
  agent that is listed and not connected. The shape is followed by the project, a space, and the id, such as
  `● landline a3f9`, so the rows of one project differ by id. An agent without a project shows its id alone, such as
  `● b7c2`. The title has no bracketed state and no state word.
- The submenu's first item is `State: <state>`, disabled, before `ID`. The state is the word the switchboard reports and
  `landline agents --json` prints, `connected` or `disconnected`, so a screen reader that cannot read a menu image still
  reads the state. There is no `active` or `idle`.
- `ID` follows `State`. `Project` follows `ID`, and `Task` follows `Project`. `Project` is left out when the agent has
  no project, and `Task` is left out when it has no task. A task is shown here and nowhere in the title.
- On the screen the row shows the colored state image as its shape and the title carries no text shape. The text output
  keeps the shape character before the title, as above.
- Each row also carries an image of the state, a solid circle for connected and a ring for disconnected. `menu --text`
  cannot show an image. The builder's unit test of state to image covers it.
- A field the agent did not register is left out. The title line shows no folder and no branch.
- `Copy id` is the only enabled item of the submenu. It copies the id and nothing else.
- The count in the icon line is the number of connected agents. An agent that is not connected does not count.

When the switchboard is unreachable there are no rows. The line `Switchboard unreachable (disabled)` takes their place.

Any failure to get the agent list is the unreachable state: a connection error, a `401` after one registration again, a
`5xx`, a body that is not the JSON list, and a missing secret. The text is then the unreachable menu, with
`icon: jack dimmed`, exit `0`, nothing on standard error, and no secret or token anywhere in the output. The build line
is then `Switchboard (build unknown)`, and `Start`, `Stop`, `Restart`, and `Rotate secret…` follow the `Not running`
rule.

## The Switchboard submenu

The first line is one of these, always disabled.

| Condition                                                                       | First line                             |
| ------------------------------------------------------------------------------- | -------------------------------------- |
| The address is not this machine's                                               | `Remote switchboard at <address>`      |
| This machine's, and `landline` is found neither next to the app nor on the path | `landline not found. Run just install` |
| This machine's, and the switchboard answered                                    | `Running at <address>`                 |
| This machine's, and the switchboard did not answer                              | `Not running`                          |

The address is `LANDLINE_URL`, or the `host` and `port` of `~/.config/landline/config.toml`, or the default `127.0.0.1`
and port `8787` ([0190](../decisions/0190-one-toml-config-names-the-switchboard-by-host-and-port.md)). An address is
this machine's when its host is `localhost`, a loopback IP such as `127.0.0.1`, `127.0.0.2`, or `[::1]`, or a name or IP
that resolves to an address of one of the machine's network interfaces. A host that does not resolve is not this
machine's. `landline` is looked for next to the app's own binary, then on the path.

`Open Log` follows `Rotate secret…` and is in the menu only when the address is this machine's. A remote switchboard
shows no `Open Log` line, because the log is on the other machine
([0230](../decisions/0230-the-person-learns-why-a-signed-request-was-refused.md)). It is enabled when
`$HOME/.local/share/landline/switchboard.out` exists and prints `Open Log (disabled)` when the file does not exist. It
does not follow the `Start`, `Stop`, `Restart`, and `Rotate secret…` rules: a server action that runs, a stopped
switchboard, and a notice on the first line leave it enabled. The text only checks the file and never creates or changes
it.

`Start` is enabled only when the first line is `Not running`. `Stop`, `Restart`, and `Rotate secret…` are enabled only
when it is `Running at <address>`. In every other case all four are disabled.

The build line is one of these, always disabled.

| Condition                                                 | Build line                               |
| --------------------------------------------------------- | ---------------------------------------- |
| `GET /v1/build` answered with a version and a commit      | `Switchboard <version> (<short commit>)` |
| It answered with a version and an empty commit            | `Switchboard <version>`                  |
| `GET /v1/build` failed with a `404`, a `5xx`, or bad JSON | `Switchboard (build unknown)`            |
| The switchboard is unreachable                            | `Switchboard (build unknown)`            |

An unstamped switchboard answers the version `dev`, so its line is `Switchboard dev`. The short commit is the first 7
characters of the commit after sanitising, followed by `-dirty` when the commit ends in it. A failure of `GET /v1/build`
alone changes nothing else in the menu. ` (differs from this app)` follows the closing parenthesis only when both the
switchboard's commit and the menu bar app's own commit are non-empty and differ, so the line reads
`Switchboard 0.2.0 (a1b2c3d) (differs from this app) (disabled)`. When either commit is empty, including a `dev`
switchboard against a stamped app, it is never shown.

## The build line of the app

`Menubar <version> (<short commit>)`, `Menubar <version>` when the build has no commit, and `Menubar dev` for a plain
`go build`. It is always disabled. It never shows a date.

## Flags

`--interval D` is accepted before and after `menu --text`. The floor of 500 milliseconds is enforced in text mode too,
so a smaller value exits `2` with the usage on standard error. A valid value changes nothing in the text.

## What the text cannot show

`menu --text` runs once and clicks nothing. The images on the agent rows, the spawn of `landline server` and
`landline setup` commands, `About Landline`, `Copy id`, the slow-request backoff, the template image, and the Dock
behavior are not reachable through it. The builder's own unit tests cover them.

## Where the app looks for the switchboard

`LANDLINE_URL` and `LANDLINE_SECRET` first, each on its own. When one is empty, the `host` and `port`, or the `secret`,
of `~/.config/landline/config.toml` stands in for it, as it does for the TUI. A machine with no `config.toml` reads an
old `config.json` instead, and with neither file the address is `127.0.0.1` at `LANDLINE_PORT` or `8787`
([0190](../decisions/0190-one-toml-config-names-the-switchboard-by-host-and-port.md)).

## Worked examples

A reachable switchboard on `127.0.0.1:8787`, both sides built from commit `a1b2c3d4e5f60718293a4b5c6d7e8f9012345678`,
two connected agents of one project and one agent with no project that is not connected, with `landline` next to the
app. The first agent has a task and the second has none:

```text
icon: jack 2
● amy-docs alpha
  State: connected (disabled)
  ID: alpha (disabled)
  Project: amy-docs (disabled)
  Task: menu bar app for ADR 0140 (disabled)
  Harness: claude-code (disabled)
  Host: mac (disabled)
  Folder: /work/docs (disabled)
  Branch: main (disabled)
  ---
  Copy id
● amy-docs bravo
  State: connected (disabled)
  ID: bravo (disabled)
  Project: amy-docs (disabled)
  Harness: claude-code (disabled)
  Host: mac (disabled)
  ---
  Copy id
○ delta
  State: disconnected (disabled)
  ID: delta (disabled)
  Harness: claude-code (disabled)
  Host: mac (disabled)
  ---
  Copy id
---
Switchboard
  Running at http://127.0.0.1:8787 (disabled)
  ---
  Start (disabled)
  Stop
  Restart
  Rotate secret…
  Open Log (disabled)
  ---
  Switchboard 0.2.0 (a1b2c3d) (disabled)
Harnesses
  Set up Claude Code
  Remove from Claude Code
  Set up Codex
  Remove from Codex
---
Menubar 0.2.0 (a1b2c3d) (disabled)
About Landline
Refresh
---
Quit
```

A reachable switchboard with no agents. No separator follows the icon line, because no line comes before it:

```text
icon: jack
Switchboard
  Running at http://127.0.0.1:8787 (disabled)
  ---
  Start (disabled)
  Stop
  Restart
  Rotate secret…
  Open Log (disabled)
  ---
  Switchboard dev (disabled)
Harnesses
  Set up Claude Code
  Remove from Claude Code
  Set up Codex
  Remove from Codex
---
Menubar dev (disabled)
About Landline
Refresh
---
Quit
```

Nothing listens on `127.0.0.1:8787`, with `landline` next to the app:

```text
icon: jack dimmed
Switchboard unreachable (disabled)
---
Switchboard
  Not running (disabled)
  ---
  Start
  Stop (disabled)
  Restart (disabled)
  Rotate secret… (disabled)
  Open Log (disabled)
  ---
  Switchboard (build unknown) (disabled)
Harnesses
  Set up Claude Code
  Remove from Claude Code
  Set up Codex
  Remove from Codex
---
Menubar 0.2.0 (a1b2c3d) (disabled)
About Landline
Refresh
---
Quit
```

A switchboard on another machine, which does not answer. `Start`, `Stop`, `Restart`, and `Rotate secret…` are disabled
whatever the answer, and `Open Log` is left out:

```text
icon: jack dimmed
Switchboard unreachable (disabled)
---
Switchboard
  Remote switchboard at http://192.0.2.10:8787 (disabled)
  ---
  Start (disabled)
  Stop (disabled)
  Restart (disabled)
  Rotate secret… (disabled)
  ---
  Switchboard (build unknown) (disabled)
Harnesses
  Set up Claude Code
  Remove from Claude Code
  Set up Codex
  Remove from Codex
---
Menubar 0.2.0 (a1b2c3d) (disabled)
About Landline
Refresh
---
Quit
```

A local switchboard that answers, with `landline` neither next to the app nor on the path:

```text
icon: jack
Switchboard
  landline not found. Run just install (disabled)
  ---
  Start (disabled)
  Stop (disabled)
  Restart (disabled)
  Rotate secret… (disabled)
  Open Log (disabled)
  ---
  Switchboard 0.2.0 (a1b2c3d) (disabled)
Harnesses
  Set up Claude Code
  Remove from Claude Code
  Set up Codex
  Remove from Codex
---
Menubar 0.2.0 (a1b2c3d) (disabled)
About Landline
Refresh
---
Quit
```

An agent whose id is `al<ESC>[31mpha<newline>br` and whose project and task hold control characters shows as one line
each, with each control character as a space. Here `<ESC>` is the escape character and `<newline>` is a line feed. The
project is `pr<ESC>[2Jo` and the task is `t<newline>ask`:

```text
● pr [2Jo al [31mpha br
  State: connected (disabled)
  ID: al [31mpha br (disabled)
  Project: pr [2Jo (disabled)
  Task: t ask (disabled)
```
