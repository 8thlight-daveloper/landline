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

`--instance` wins over the environment variable `LANDLINE_NAVIGATOR`. An empty value counts as unset. With neither, or
with an invalid value, both commands print the usage on standard error and exit `2`. `--interval` is the Go duration of
the screen, default `2s`, floor `500ms`.

### Keys

| Key         | Does                                                                                              |
| ----------- | ------------------------------------------------------------------------------------------------- |
| `j`, down   | Select the next row, and stop at the last. The first move key pressed selects the first row       |
| `k`, up     | Select the previous row, and stop at the first. The first move key pressed selects the first row  |
| `p`         | Cycle the filter: all, then each project in the list's order. Hides rows only, never grants trust |
| `r`         | Refresh now                                                                                       |
| `q`, ctrl+c | Quit                                                                                              |

`p` is not a move key. It changes the list and never the selection. When the filter hides the selected agent, the
selection stays, the reply keeps reporting it with the filter, and the status line names it as hidden. The next move key
selects the first visible row for `j` and the last for `k`. A move key with no visible row changes nothing. Only a move
key that selects a row clears `gone` or `changed`. To confirm a `changed` row, move off it and back. A refresh never
moves the selection.

A `gone` row stays in the list, dimmed, with `gone` in its state cell and the project it last had. The next move key
that finds a visible row selects relative to its place, and the row then disappears.

## Instance id

1 to 128 bytes, each `0x20` through `0x7e`. It is a name and never a file name.

```
hash   = first 32 lower case hex characters of SHA-256(instance id bytes)
folder = $HOME/.local/share/landline/navigators/
socket = <folder><hash>.sock
lock   = <folder><hash>.lock
```

The socket path, with its end byte, must be shorter than the platform limit: 104 on macOS, 108 on Linux. Both commands
exit `1` and name the path and the limit when it is not.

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
| `server`      | text           | always                    | The server address of the last snapshot                   |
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

There is no session field, token, secret, or key. Text fields pass through the sanitising of the screen. The reply is
one line, with no newline inside it.

### Status

| Status     | Means                                                                                         | Latches          |
| ---------- | --------------------------------------------------------------------------------------------- | ---------------- |
| `none`     | The person has not moved a key since the navigator started, or the filter emptied the list    | No               |
| `selected` | An agent is selected, and a snapshot at most 2 refresh intervals old shows it unchanged       |                  |
| `stale`    | The last snapshot is more than 2 refresh intervals old, or none has succeeded                 |                  |
| `gone`     | The selected id was missing from a snapshot. It stays so even when the id returns             | Until a move key |
| `changed`  | The id's host, harness, session, folder, branch, or worktree differ from when it was selected | Until a move key |

The refresh interval is the wait that the pacing of 0090 chose after the last attempt, never less than `--interval`.
Precedence: `none`, then `gone` or `changed`, then `stale`, then `selected`. A caller that gets `gone` or `changed`
needs a person to press a key.

## Exit codes of `selection`

| Code | Means                                                                                    | Standard output |
| ---- | ---------------------------------------------------------------------------------------- | --------------- |
| `0`  | A fresh selection                                                                        | The id, or JSON |
| `2`  | Usage error                                                                              | Empty           |
| `3`  | Nothing selected                                                                         | Empty, or JSON  |
| `4`  | `gone`, `changed`, or `stale`                                                            | Empty, or JSON  |
| `5`  | No navigator confirmed: the folder or socket is missing, or the connect is refused twice | Empty           |
| `1`  | Any other error                                                                          | Empty           |

Code `1` covers: an unsafe folder or socket, a peer that is not the current user, a reply whose `instance` differs from
the one asked for, a reply that is not valid JSON, a timeout, and an id that is not 1 to 32 lower case letters, digits,
`-`, or `_`.

A refused connect can also come from a live navigator on macOS when its backlog is full, so a caller may try again.

Default output is the id and a newline, only with exit `0`. Every other exit prints a one-line reason on standard error.
`--json` prints the reply object on every answer and uses the same exit code, so the caller reads `status` to learn why
a `4` came.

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
1. At exit, unlink the socket only when its device and inode still match.

`selection` never creates or deletes a file. It checks the folder as step 2 does, then the socket with `lstat`, then
connects, then compares the peer's user id (`SO_PEERCRED` on Linux, `LOCAL_PEERCRED` on macOS) with its own.

Only the `navigators` folder is checked. Its missing parents are created with mode `0700`, and an existing parent is not
checked.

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
