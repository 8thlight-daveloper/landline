# Navigator selection

The formats of `landline navigate` and `landline selection`, as
[0340](../decisions/0340-a-local-navigator-selects-an-agent-and-a-command-reports-the-selection.md) decides them. A
selection is a display hint. It never proves which agent holds an id, and a program must not use it to reveal or end an
agent.

## Commands

```
landline navigate --instance <id> [--project <p>] [--interval D]
landline selection --instance <id> [--json]
```

`--instance` wins over the environment variable `LANDLINE_NAVIGATOR`. An empty or absent `--instance` falls back to the
variable, and an empty variable counts as unset. An invalid `--instance` does not fall back. With no value, or with an
invalid value, both commands print the usage on standard error and exit `2`. `--interval` is the Go duration of the
screen, default `2s`, floor `500ms`.

### Keys

| Key         | Does                                                                                              |
| ----------- | ------------------------------------------------------------------------------------------------- |
| `j`, down   | Select the next row, and stop at the last. The first move key pressed selects the first row       |
| `k`, up     | Select the previous row, and stop at the first. The first move key pressed selects the first row  |
| `p`         | Cycle the filter: all, then each project in the list's order. Hides rows only, never grants trust |
| `r`         | Refresh now                                                                                       |
| `q`, ctrl+c | Quit                                                                                              |

`p` is not a move key. It changes the list and never the selection. When the filter hides a live selected agent, the
selection stays, the reply keeps reporting it with the filter, and the status line names it as hidden. A `gone`
selection follows the ghost row rule below instead. The next move key selects the first visible row for `j` and the last
for `k`. A move key with no visible row changes nothing. A move key that lands on a row clears `gone` and `changed`,
including a key that lands on the same row because it stopped at the first or last row, and the compared fields are then
the current values of that row. A refresh never moves the selection. From a project filter that has no row, `p` goes to
all.

A move key is ignored whenever the last snapshot is more than 2 waits old or none has succeeded, whatever status the
reply reports, so a latched `gone` or `changed` stays until a fresh snapshot lets the key land. Example: the server is
down and the selection is `gone`, so `j` does nothing until a snapshot succeeds. A `gone` row stays in the list, dimmed,
with `gone` in its state cell and the project it last had. It keeps its sort position, where its last known fields sort
in the screen order, and it follows the filter like any row. The next `j` selects the first visible row other than the
ghost row at or after that position, or the last such row when none follows. The next `k` selects the last visible row
other than the ghost row before it, or the first such row when none precedes. The ghost row then disappears. When the
same id returns, both rows show, reverse video stays on the ghost row while the selection is `gone`, and a move key that
lands on the live row of that id is an ordinary move that clears `gone` and sets the new baseline. With no visible row
other than the ghost row, the selection stays `gone` and the ghost stays. A ghost's project does not add a project to
the `p` cycle. A `changed` selection whose agent then leaves is `gone`.

`navigate` with standard input or output that is not a terminal prints the usage on standard error and exits `2`.

## Instance id

1 to 128 bytes, each `0x20` through `0x7e`. It is a name and never a file name.

```
hash   = first 32 lower case hex characters of SHA-256(instance id bytes)
folder = $HOME/.local/share/landline/navigators/
socket = <folder><hash>.sock
lock   = <folder><hash>.lock
```

The socket path may be at most 103 bytes on macOS and 107 on Linux, not counting the end byte. A path of exactly that
length is allowed, and a test covers the boundary. Both commands exit `1` and name the path and the limit when it is
longer.

## Protocol

The query command connects to the socket, writes `selection\n`, and reads one line of JSON, all within 2 seconds. It
exits `1` with a timeout message after that. The navigator reads one line of at most 64 bytes with a 2 second deadline,
answers once, and closes. It serves each connection in its own goroutine, at most 16 at once, and closes any further
connection at once. A line that is not `selection` gets `{"error":"unknown request"}`, and the query command exits `1`.

### Reply

| Field         | Type           | Present                   | Holds                                                     |
| ------------- | -------------- | ------------------------- | --------------------------------------------------------- |
| `status`      | text           | always                    | `selected`, `none`, `gone`, `changed`, or `stale`         |
| `instance`    | text           | always                    | The instance id exactly as the navigator was started with |
| `filter`      | text or `null` | always                    | The project filter, or `null` for all                     |
| `server`      | text           | always                    | The server address from the config, never from a snapshot |
| `snapshot_at` | RFC 3339 UTC   | after a first snapshot    | When the last successful snapshot was taken               |
| `identity`    | text           | when an agent is selected | Always `unverified`                                       |
| `id`          | text           | when an agent is selected | The agent id                                              |
| `host`        | text           | when an agent is selected | The host the agent claimed                                |
| `harness`     | text           | when an agent is selected | The harness the agent claimed                             |
| `project`     | text           | when an agent is selected | The project, empty when none                              |
| `state`       | text           | selected, stale, changed  | `connected` or `disconnected`. Absent for `gone`          |

"When an agent is selected" means every status except `none`. Values come from the latest snapshot. `gone` carries the
values of the last snapshot that held the agent. `changed` carries the current values, and the reply never says which
field differed. The project is not compared, because `POST /v1/attach` updates it on a live registration.

A `none` reply can come before any snapshot, so a caller cannot tell a server that is down from nothing selected.

The compared fields are the fields of a row of `GET /v1/agents`, as `Agent` in `tui/internal/hubclient/types.go` and
`AgentInfo` in `internal/model/model.go` carry them.

There is no session field, token, secret, or key. Text fields pass through the sanitising of the screen. The reply is
one line, with no newline inside it.

### Status

| Status     | Means                                                                                         | Latches          |
| ---------- | --------------------------------------------------------------------------------------------- | ---------------- |
| `none`     | No move key has selected a row since the navigator started                                    | No               |
| `selected` | An agent is selected, and the last snapshot is at most 2 waits old and shows it unchanged     |                  |
| `stale`    | The last snapshot is more than 2 waits old, or none has succeeded                             |                  |
| `gone`     | The selected id was missing from a snapshot. It stays so even when the id returns             | Until a move key |
| `changed`  | The id's host, harness, session, folder, branch, or worktree differ from when it was selected | Until a move key |

The wait is the sleep that the pacing of 0090 sets after an attempt ends: `--interval`, or twice the attempt's duration
when the attempt took longer than the interval, whether it succeeded or failed, counting any re-register inside it. The
wait of the last finished attempt is the one used. `r` starts an attempt like the timer's, and is refused while one
runs. When no snapshot has succeeded, the selection is stale outright. An attempt that outlasts 2 waits of the previous
attempt, counted from the last snapshot, makes the selection report `stale` while it runs, and a single spike can
flicker it. This is accepted, because the snapshot is old. A unit test with an injected clock owns the boundary of
exactly 2 waits. Age uses the monotonic clock from the moment the snapshot arrived. `snapshot_at` shows that moment to
the second and is never compared. A failed attempt does not mark the selection stale at once. Precedence: `none`, then
`gone`, then `changed`, then `stale`, then `selected`. A `gone` agent stays `gone` over an earlier `changed`. A caller
that gets `gone` or `changed` needs a person to press a key.

## Exit codes of `selection`

| Code | Means                                                                                                | Standard output |
| ---- | ---------------------------------------------------------------------------------------------------- | --------------- |
| `0`  | A fresh selection                                                                                    | The id, or JSON |
| `2`  | Usage error                                                                                          | Empty           |
| `3`  | Nothing selected                                                                                     | Empty, or JSON  |
| `4`  | `gone`, `changed`, or `stale`                                                                        | Empty, or JSON  |
| `5`  | No navigator confirmed: the folder or socket is missing, or the connect is refused or `EAGAIN` twice | Empty           |
| `1`  | Any other error                                                                                      | Empty           |

Code `1` covers: an unsafe folder or socket, a peer that is not the current user, a reply whose `instance` differs from
the one asked for, a reply that is not valid JSON, a timeout, no reply, and an agent id in the reply that is not 1 to 32
lower case letters, digits, `-`, or `_`. The last gives empty standard output in both modes, and so does every other
exit `1`, including with `--json`.

The query command accepts only one line that ends with a newline, with no bytes after it, that is a JSON object within
64 KiB and has a known `status`, and that holds an `id` unless the status is `none`. Anything else is exit `1`. It works
inside one 2 second budget, from the start of the command, over its checks, the non-blocking connect with a deadline,
the retry delay, and the reply. When the retry delay would pass the budget, it skips the retry and answers `5`:

| Case                                                                          | Answer                          |
| ----------------------------------------------------------------------------- | ------------------------------- |
| The socket vanishes between the check and the connect                         | `5`                             |
| The connect is refused, or fails with `EAGAIN`                                | Wait 100 ms, try once more, `5` |
| The connect does not finish within the budget                                 | `1`, timeout                    |
| The navigator closed the connection with no bytes, as it does past 16 at once | `1`, no reply                   |

A full backlog gives `ECONNREFUSED` on macOS and `EAGAIN` on Linux, so a live navigator can answer `5`, and a caller may
try again. A raw client that sends a line over 64 bytes, or no newline, gets no reply. The query command never sends
one.

Default output is the agent id and a newline, only with exit `0`. Every non-zero exit prints a one-line reason on
standard error, in both modes. `--json` prints the reply object on every answer except an exit `1`, where standard
output is empty, and uses the same exit code, so the caller reads `status` to learn why a `4` came.

## Lifecycle checks

`navigate` does these in order and exits `1` with a message at the first failure. It changes nothing it refuses.

1. Validate the instance id and the socket path length.
1. Create the folder with mode `0700` when it is missing. Then `lstat` it: a directory, not a symlink, owned by the
   current user, mode `0700`.
1. Open the lock file with no symlink following and mode `0600`. Check that it is a regular file owned by the current
   user with no group or other permission bit. Take `flock` exclusive and non-blocking. A held lock means a live
   navigator.
1. `lstat` the socket path. Missing is fine. A socket owned by the current user is unlinked. Anything else is refused.
1. Set umask `0177`, bind, and restore the umask, before the screen starts. Turn off unlink on close for the listener.
   Record the socket's device and inode.
1. At exit, unlink the socket only when its device and inode still match, and then release the lock. `SIGHUP`, `SIGINT`,
   and `SIGTERM` count as a quit and run this step. `SIGKILL` and a crash leave a stale socket.

`selection` never creates or deletes a file. It checks the folder as step 2 does, then the socket with `lstat`, then
connects, then compares the peer's user id (`SO_PEERCRED` on Linux, `LOCAL_PEERCRED` on macOS) with its own.

Only the `navigators` folder is checked. Its missing parents, `~/.local/`, `~/.local/share/`, and
`~/.local/share/landline/`, are created with mode `0700`, and an existing parent is not checked, even if a group or
anyone can write to it. Another user who can write there could swap the folder between the check and the open, which can
deny service, and cannot read a reply: the owner checks and the peer check refuse a folder, socket, or peer that is not
the person's.

The folder must be on a local file system. `flock` over NFS and similar mounts is unreliable, and a navigator could then
run twice for one instance.

## What a caller may do

A selection shows what the person chose. A caller may highlight or focus it. A message sent to the id reaches whoever
holds the id now, so a caller sends nothing through it that it would not send to any agent of the project, and never a
secret. Revealing an agent or ending one from a selection is not allowed.

## Worked examples

The agents are fictional: `alpha` is the id `a3f9` on host `devbox`, and `bravo` is `b7c2`.

A fresh selection:

```
$ landline selection --instance rex-1
a3f9
$ echo $?
0
```

Nothing selected yet:

```
$ landline selection --instance rex-1
landline: nothing is selected
$ echo $?
3
```

The agent left:

```
$ landline selection --instance rex-1
landline: the selected agent a3f9 is gone. Move the selection in the navigator
$ echo $?
4
```

No navigator for the instance:

```
$ landline selection --instance rex-2
landline: no navigator is running for this instance
$ echo $?
5
```

JSON, with a filter on:

```
$ landline selection --instance rex-1 --json
{"status":"selected","instance":"rex-1","filter":"landline","server":"127.0.0.1:7777","snapshot_at":"2026-12-07T21:30:02Z","identity":"unverified","id":"a3f9","host":"devbox","harness":"claude-code","project":"landline","state":"connected"}
```

JSON when the identity fields changed, with the exit code `4`. The values are the current ones:

```
{"status":"changed","instance":"rex-1","filter":null,"server":"127.0.0.1:7777","snapshot_at":"2026-12-07T21:30:04Z","identity":"unverified","id":"b7c2","host":"devbox","harness":"codex","project":"landline","state":"connected"}
```

JSON when the agent left, with the exit code `4`. The values are the last known, and there is no `state`:

```
{"status":"gone","instance":"rex-1","filter":null,"server":"127.0.0.1:7777","snapshot_at":"2026-12-07T21:30:06Z","identity":"unverified","id":"b7c2","host":"devbox","harness":"codex","project":"landline"}
```

JSON with a project filter that hides the selected agent. The selection stays, and the filter says why the row is not on
screen. The exit code is `0` while the snapshot is fresh and `4` once it is stale:

```
{"status":"selected","instance":"rex-1","filter":"docs","server":"127.0.0.1:7777","snapshot_at":"2026-12-07T21:30:08Z","identity":"unverified","id":"a3f9","host":"devbox","harness":"claude-code","project":"landline","state":"connected"}
```

### Calling it from a shell

A pipe returns the status of its last command, so `landline selection | head -1` reports success when the first command
failed. Handle failure explicitly:

```sh
if id=$(landline selection --instance "$LANDLINE_NAVIGATOR"); then
  echo "selected $id"
else
  status=$?
  case $status in
    3) echo "nothing selected" ;;
    4) echo "selection gone, changed, or stale" ;;
    5) echo "no navigator running" ;;
    *) echo "selection failed with $status" ;;
  esac
fi
```

With `set -o pipefail`, a pipe fails when any command fails, and the caller still has to read the status.

Two navigators for one instance:

```
$ landline navigate --instance rex-1
landline: a navigator for this instance is already running
$ echo $?
1
```
