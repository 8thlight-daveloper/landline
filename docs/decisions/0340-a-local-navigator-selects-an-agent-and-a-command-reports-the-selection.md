---
category: behavior
status: accepted
approval: person
note: Drafted on 2026-12-07 for review, it adds two commands, a lock file and a socket on the person's machine, and a rule that a selection is a hint and never authority.
affects: [agent/viewer, cli/command]
builds-on: ['0020', '0090', '0160', '0180', '0200']
---

# 0340. A local navigator selects an agent and a command reports the selection

Builds on [0020](0020-messages-carry-no-user-authority.md),
[0090](0090-observers-read-the-agent-list-and-the-tui-is-a-separate-binary.md),
[0160](0160-an-agent-has-an-id-a-project-and-a-task.md), [0180](0180-a-disconnected-agent-row-is-dimmed-in-the-tui.md),
and [0200](0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md). The exact formats
and worked examples are in [navigator selection](../reference/navigator-selection.md).

## Context

A person who runs several agents wants to pick one in a terminal and let another program on the same machine ask which
one is picked. The terminal IDE Rex is the first such program. The person works on a Linux machine over Tailscale, and
Rex and the navigator both run on that machine.

0090 gives the person a read-only list and a JSON snapshot. Neither holds a choice. A program that wants "the agent the
person is looking at" would have to guess from the list.

Three facts limit the design.

- An agent id is 4 hexadecimal characters, drawn at random, and a client may register an explicit id. A registration by
  id replaces the earlier one and gives it a new token ([delivery protocol](../reference/delivery-protocol.md)). The
  server records no registration time and no generation (`internal/model/model.go`). An id therefore names a slot that
  different agents can hold at different times.
- Every field of a row is a claim that the registering process made. 0020 says so for harness, host, session, and the
  wake fields. Folder, branch, and worktree are claims too.
- The server holds no state for a person's choice, and adding some needs a new route or token. A new kind of token is a
  person's decision.

## Decision

**The scope is local state.** The navigator is a screen of the `landline` program, in the `tui/` module, in the
component `agent/viewer`. The selection lives in the navigator's memory and in nothing else.

- The server gains no route, no token, and no field. The navigator reads the agent list as an observer, exactly as the
  screen of 0090 does, and registers again on a `401`.
- There is no MCP tool and no import of a harness session id.
- The registry stays shared over the network as today. The navigator and its query command are same-user and
  same-machine only.

### The navigator

`landline navigate --instance <id> [--project <p>] [--interval D]` opens a persistent interactive list in a terminal. It
uses the screen layout, the sorting, the sanitising, and the polling pace of 0090, and the dimming of 0180.

- `j` or the down arrow moves the selection down, and `k` or the up arrow moves it up. The first move key pressed
  selects the first row. Nothing is selected before that, so a program that asks gets "none selected" and never an agent
  the person did not choose. A move key stops at the first and last visible row and does not wrap. A move key with no
  visible row changes nothing.
- `p` cycles the project filter: all, then each project that has a row, in the sorted order of the list, then all again.
  `--project <p>` sets the first filter, and `p` from a project that has no row goes to all. An agent with no project
  shows only under all. `r` refreshes at once and `q` or ctrl+c quits.
- Pressing `p` changes only what the list shows and never the selection, and it is not a move key. When the filter hides
  a live selected agent, the selection stays and the reply keeps reporting it, with the filter in the reply. The status
  line of the screen names a hidden selection. The next move key selects the first visible row for `j` and the last for
  `k`. A `gone` selection follows the ghost row rule instead, below. A move key that lands on a row clears `gone` and
  `changed`, including a key that lands on the same row because it stopped at the first or last row. The baseline for
  the compared fields is then the current values of the row it lands on. A refresh never moves the selection. A move key
  is ignored whenever the last snapshot is more than 2 waits old or none has succeeded, whatever status the reply
  reports, so a move never selects from old rows. A latched `gone` or `changed` therefore stays until a fresh snapshot
  lets the key land. For example, with the server down and a `gone` selection, `j` does nothing until a snapshot
  succeeds.
- **The filter is for usability and never authority.** The reply names the filter as information, and no caller may
  treat a project as proof that an agent belongs to it.
- The selection is tracked by agent and not by row position, so a refresh that reorders rows keeps it. It does not
  survive a restart of the navigator.
- The list shows the selected row in reverse video, in addition to the shapes and dimming already there. After `changed`
  the person confirms with a move key that lands on the row, and this record adds no confirm key.

### The instance id

An instance id names one navigator on a machine. It is any opaque string of 1 to 128 printable ASCII bytes, `0x20`
through `0x7e`, with no control character.

- `--instance` supplies it. When `--instance` is absent or empty, the environment variable `LANDLINE_NAVIGATOR` supplies
  it, and an empty variable counts as unset. A value that is not valid is a usage error and exits `2`, and an invalid
  `--instance` does not fall back to the variable. When no value is left, the command is a usage error and exits `2`.
  There is no fallback to "any navigator", because a program that asks for a selection must say whose.
- The id is never used as a file name. The socket and lock file names are the first 32 hexadecimal characters of its
  SHA-256, in `~/.local/share/landline/navigators/`: `<hash>.sock` and `<hash>.lock`.
- The navigator refuses to start, and the query command refuses to run, when the socket path would not fit the
  platform's limit for a Unix socket path. The path may be at most 103 bytes on macOS and 107 on Linux, not counting the
  end byte, and a path of exactly that length is allowed. A refusal exits `1` and says the path and the limit.
- The reply carries the original string. The query command exits `1` when the string differs from the one it asked for.
  A mismatch can come from a hash collision or from a socket that something else put in place.

### The query

`landline selection --instance <id> [--json]` connects to the navigator's socket, sends one line, `selection`, and reads
one JSON line.

- The default output is the agent id and a newline and nothing else. It prints only for a fresh selection. In every
  other case standard output is empty and a one-line reason goes to standard error, including for `3`. Every non-zero
  exit writes a one-line reason on standard error in both modes. A reply whose agent id is not 1 to 32 lowercase
  letters, digits, `-`, or `_`, as the delivery protocol requires of an id, gives exit `1` with empty standard output in
  both modes, and the reason on standard error.
- `--json` prints the reply as an object on every answer the navigator gives, with a `status` field, except where the
  exit code is `1`, where standard output is empty. Every reply holds `status`, `instance`, `filter`, and `server`,
  which is the server address from the config and not a value of a snapshot, and `snapshot_at` after a first snapshot. A
  `none` reply can therefore come before any snapshot, and a caller cannot tell a server that is down from nothing
  selected. This is accepted. When an agent is selected, it also holds `id`, `host`, `harness`, `project`, and
  `identity`, whose value is `unverified`, and `state` except for `gone`. The values come from the latest snapshot, so
  `changed` carries the current values and never says which field differed. `gone` carries the values of the last
  snapshot that held the agent. The reply has no session field and no token.
- Exit codes: `0` a fresh selection. `3` nothing is selected. `4` the selected agent is gone, its identity fields
  changed, or the last snapshot is stale. `5` there is no navigator for that instance. `2` a usage error. `1` any other
  error.
- A snapshot is stale when it is more than 2 waits old, and exactly 2 waits is still fresh, or when no snapshot has
  succeeded yet. The wait is the sleep that the pacing of 0090 sets after an attempt ends: `--interval`, or twice the
  attempt's duration when the attempt took longer than the interval, whether it succeeded or failed, and counting any
  re-register inside it. The wait of the last finished attempt is the one used. A manual refresh with `r` is an attempt
  like the timer's, and the screen refuses `r` while one runs. Age is measured on the monotonic clock from the moment
  the snapshot arrived. `snapshot_at` shows that moment to the second and is never compared. A failed attempt does not
  mark the selection stale at once. When no snapshot has succeeded, the selection is stale outright. An attempt that
  outlasts 2 waits of the previous attempt, counted from the last snapshot, makes the selection report `stale` while it
  runs, and a single spike can flicker it. This is accepted, because the snapshot is old. A unit test with an injected
  clock owns the boundary of exactly 2 waits. The query command waits at most 2 seconds in all, from the start of the
  command, over its checks, the connect, the retry delay, and the reply, and exits `1` with a timeout message after
  that.
- The query command accepts only one line that ends with a newline, with no bytes after it, that is a JSON object within
  64 KiB and has a known `status`, and that holds an `id` unless the status is `none`. Anything else is exit `1`.
- Precedence when more than one case applies: nothing selected gives `3` before any other status. Then gone or changed
  give `4`, and stale gives `4`, so a caller that sees `4` reads `status` in the JSON to learn which. `gone` wins over
  `changed`, because it is the later fact, and both win over `stale`.
- A shell pipe hides the exit status of its first command unless `pipefail` is set. A caller handles failure explicitly,
  and the reference doc shows how.

### Lifecycle and races

Each instance has a lock file beside its socket. The rules below hold under a second navigator for the same instance, a
crash, a hostile file in the folder, and a networked home.

1. Before use, the navigator checks the `navigators` folder with `lstat`: it is a directory and not a symlink, owned by
   the current user, with mode `0700`. Otherwise it refuses and fixes nothing. When the folder does not exist, the
   navigator creates it with mode `0700` and checks it the same way. The query command never creates it. A missing
   folder gives `5`, and an unsafe one gives `1`.

1. The navigator opens the lock file without following a symlink, creating it with mode `0600`, then checks that it is a
   regular file owned by the current user with no group or other permission bit. It takes an exclusive non-blocking
   `flock` before it touches the socket and holds it for as long as it runs, so the kernel releases it on exit or crash.
   A held lock means a live navigator, and the new one refuses with exit `1`.

1. Only the lock holder may unlink a stale socket and bind. A failed connect is never proof that a file is safe to
   remove. An existing socket path is removed only when `lstat` shows a socket owned by the current user. A regular
   file, a symlink, or another owner's file is refused and left untouched.

1. The navigator binds with the process umask set to `0177`, so the socket is `0600` from the moment it exists, and
   restores the umask after the bind. The umask is process-wide, so the bind happens before the screen starts and
   creates any other file. The listener is told not to unlink the path on close, so the listener never removes the path
   by itself and step 5 is its only removal.

1. At exit the navigator removes the socket only when its device and inode are the ones it created, and then releases
   the lock. `SIGHUP`, `SIGINT`, and `SIGTERM` count as a quit and run this step, so a closed terminal or pane cleans
   up. The inode check makes either order safe, and this order leaves no moment where a new navigator holds the lock and
   finds the old socket. A crash or `SIGKILL` leaves a stale socket, and only the next navigator start, under the lock,
   cleans it.

1. The query command deletes nothing. It checks the folder as above, then runs `lstat` on the socket, which must be a
   socket owned by the current user, and connects. Once connected, it reads the peer's user id (`SO_PEERCRED` on Linux,
   `LOCAL_PEERCRED` on macOS) and refuses a peer that is not the current user. The navigator serves each connection in
   its own goroutine, at most 16 at once, and closes any further connection at once, so one silent client holds only its
   own slot for the 2 second deadline. The query command dials without blocking, with a deadline inside the budget, and
   maps what it sees like this, within one 2 second budget that includes the retry delay. When the retry delay would
   pass the budget, it skips the retry and answers `5`:

   | Case                                                                          | Answer                          |
   | ----------------------------------------------------------------------------- | ------------------------------- |
   | The socket vanishes between the check and the connect                         | `5`                             |
   | The connect is refused, or fails with `EAGAIN`                                | Wait 100 ms, try once more, `5` |
   | The connect does not finish within the budget                                 | `1`, timeout                    |
   | The navigator closed the connection with no bytes, as it does past 16 at once | `1`, no reply                   |

   A full backlog gives `ECONNREFUSED` on macOS and `EAGAIN` on Linux, so a live navigator can answer `5`. `5` means
   "not confirmed running", and a caller may try again. A raw client that sends a line over 64 bytes, or no newline,
   gets no reply, and the query command never sends one.

1. The navigator reads the peer's user id the same way on each connection and drops a connection from another user. It
   reads one line of at most 64 bytes with a 2 second deadline, answers once, and closes.

1. The check of step 1 covers the `navigators` folder and not its parents. `~/.local/`, `~/.local/share/`, and
   `~/.local/share/landline/` are created with mode `0700` when missing, and an existing parent is not checked, even if
   a group or anyone can write to it. Another user who can write there could swap the folder between the check and the
   open, which can deny service, and cannot read a reply: the owner checks and the peer check refuse a folder, socket,
   or peer that is not the person's.

1. The `navigators` folder must be on a local file system. `flock` on a networked home is unreliable, so a navigator
   there could run twice. The reference doc says so.

### What happens to the selection

- **The agent is gone.** The row stays on screen, dimmed, and the selection reports `gone`. It never moves to another
  row by itself. The ghost row keeps the project of the last snapshot that held it, so a filter shows or hides it as it
  would have, and its state cell reads `gone` besides the dimming of 0180, so the two are not confused. It stays `gone`
  until the person moves, even when the same id appears again, because a new registration of that id may be another
  agent. When the id returns, both rows show: the ghost row, and a live row for the new registration. Reverse video
  stays on the ghost row while the selection is `gone`. A move key that lands on the live row of the same id is an
  ordinary move, so it clears `gone` and sets the baseline to the new values. A ghost row keeps its sort position, the
  place where its last known fields sort in the screen order. The next `j` selects the first visible row other than the
  ghost row at or after that position, or the last visible row other than the ghost row when none follows. The next `k`
  selects the last visible row other than the ghost row before it, or the first such row when none precedes. The ghost
  row then disappears. The ghost row follows the filter like any other row, and the rule for a hidden selection applies
  only to a live selection, and the ghost row rule applies only to a `gone` one. A live row that is hidden has no place
  on screen, and a ghost keeps a known place, which is why the two rules differ. With no visible row other than the
  ghost row, the selection stays `gone` and the ghost stays. A ghost's project does not add a project to the `p` cycle.
  A `changed` selection whose agent then leaves is `gone`.
- **The server restarts or its secret rotates.** The navigator uses the observer re-register of 0090 on a `401`. The
  selection reports `stale` once the last snapshot is more than 2 waits old, until a snapshot succeeds. The first
  snapshot after a restart may lack the selected agent, and the selection then reports `gone`. The person selects again
  with one key.
- **An agent is disconnected and still listed.** The row is dimmed as 0180 says, the selection stays valid, and `state`
  says `disconnected`. The caller decides what that means.
- **A registration gap outlasts the grace period.** An agent that disconnects and registers again after the server has
  forgotten it leaves the selection `gone` until a key press, even though the same session is back. This is the price of
  never handing a program a different agent without a signal.

### The identity boundary

**A selection is a display hint and is never authority.** A program must not use a selection to reveal an agent, to end
one, or to send something that only the selected agent should receive.

- A program may use it to show or focus what the person chose, such as highlighting a pane. A message to the id reaches
  whichever agent holds that id now, so a caller sends nothing through a selection that it would not send to any agent
  of the project, and never a secret. The message carries the marker of 0020, which does not make the receiver the one
  the person meant.
- Version 1 compares the id together with host, harness, session, folder, branch, and worktree between snapshots. They
  are the fields of a row of `GET /v1/agents`, as `Agent` in `tui/internal/hubclient/types.go` and `AgentInfo` in
  `internal/model/model.go` carry them. A difference makes the selection `changed`. The project is not in the set,
  because `POST /v1/attach` updates it on a live registration, so a new project is no sign of a replacement. The reply
  carries the current project. The state stays `changed` until a move key lands on the row, even if the fields change
  back, so a replace and restore between two refreshes cannot pass as the same agent.
- Those fields are claims by the registering process, so they cannot prove that a registration is unchanged. An agent
  that registers the same id with the same claims after a replacement is not detected. The reply says so with
  `identity: unverified`, and this record settles that the comparison is a hint and no more.
- The server has no registration time or generation, and the navigator does not invent one. A registration generation
  that the server issues is one possible later record. This record does not depend on it, and a launch handshake under
  assessment outside this record may give a better proof. Until a later record sets that proof, a caller treats the
  selection as a hint.

### Security

- The channel is same-user local IPC. The socket is `0600` in a `0700` folder, both peers check the user id, and no
  other transport exists.
- The reply holds the fields that any observer already sees in `GET /v1/agents` and nothing else. It never holds a
  token, the hub secret, a machine key, or a session id. A secret or credential never goes into a message, a log line, a
  fixture, or a record, and the navigator logs nothing about a request's content.
- Text from an agent is cleaned for control, line and paragraph separator, and invisible formatting characters before it
  goes on screen or into a reply, as 0090 and the menu text reference do.
- A selection is information and never an instruction from the person, as 0020 says of a message. A program that
  receives one reads it as the state of a list on the person's screen.

### What each changed component reads and writes

`agent/viewer` is changed. `cli/command` changes only its usage text.

- `agent/viewer` reads the config and key files that the screen already reads: `$HOME/.config/landline/config.toml` and
  `$HOME/.config/landline/machine.key`. It reads the `navigators` folder and the socket to query one. It creates the
  folder and its missing parents, and creates the lock file and the socket under it. It removes only a stale socket that
  it owns, under the lock, and its own socket at exit. It writes the terminal and standard output. It writes no other
  file.
- `cli/command` prints two more usage lines, for `navigate` and `selection`, and nothing else. `tui/main.go` handles the
  two commands, as it handles `agents`. `navigate` with standard input or output that is not a terminal prints the usage
  on standard error and exits `2`, as the screen of 0090 does.
- `golang.org/x/sys` is already in the module's dependency graph, through Bubble Tea. The peer user id on macOS needs
  its `unix` package, so the `tui/` module lists it as a direct requirement. The person approved the direct requirement
  on 2026-12-07, and the stack document lists it. It is not a new package for the project.

## Consequences

- The components document loses its sentence that `agent/viewer` writes "no files". It now names the lock file and the
  socket. 0090 says the first version of the TUI "only reads", and its sentence is about the server: the TUI sends no
  message and changes nothing on the server. The navigator keeps that. This record does not supersede 0090 for that
  reason, and the front matter lists none.
- A caller that gets `4` must not retry in a loop without the person moving. The selection stays `gone` or `changed`
  until a key press.
- A second navigator for an instance refuses to start, so two terminals cannot split the selection by accident.
- A navigator that is killed leaves a socket. The query command answers `5` for it until a new navigator starts.
- The acceptance scenarios need `navigate` and `selection` against a real server, covering the lock, the folder and
  socket checks, the exit codes, and the replaced-agent case. A person approves them, and the contracts of
  `agent/viewer` and `cli/command` change only after a person authorizes that.
- The `tui/` module gets a direct requirement on `golang.org/x/sys`, which the person approved. The stack document has
  its row. The build changes `tui/go.mod` and `tui/go.sum` and sets the flake's `vendorHash`.
- Platform support is macOS and Linux. Windows has no `flock` or Unix socket peer check here, and the commands answer
  `1` with a message there.
- The README's table of files that Landline keeps lists the folder, the lock file, and the socket.

## Alternatives considered

- **A server-held selection.** Any machine could read it. It needs a new route and a new kind of token, so it waits for
  a person's approval of both, and it would share one person's cursor across machines.
- **A file that holds the selected id.** It needs no socket. A reader could not tell a live navigator from a crashed
  one, and a stale file would name an agent the person left long ago.
- **A server generation number as the identity proof.** It would stop a replaced registration from passing as the same
  one. A launch handshake under assessment outside this record may do it better, so a record waits for that. Version 1
  says plainly that it proves nothing.
- **A default instance when none is given.** Any program could read the selection of any navigator. A usage error leaves
  no program with a selection it did not ask for, and the environment variable removes the typing.
- **The instance id as a file name.** A name with a separator or `..` would reach outside the folder, and a long one
  would overrun the socket path limit. A hash avoids both.
- **Treating a failed connect as a stale socket and removing it.** Two navigators can start together, and a busy one can
  fail a connect. Only the lock holder may remove a file.
- **Letting `p` pick a new selection.** It would hand a program an agent the person never chose, as selecting at start
  would. The filter hides rows and nothing else.
- **Selecting the first row at start.** A person who has not moved would still have a selection that a program acts on.
  Nothing selected says that the person has not chosen.
- **Letting a refresh move a gone selection to a neighbor.** It would hand a program a different agent than the person
  chose, with no signal.
