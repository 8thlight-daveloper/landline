# Steering a running turn

A direction and not a decision. Nothing here is built and no record depends on it. The person has stated one direction:
only a parent may steer its children, and steering waits for a parent and child hierarchy. How a parent link is proved,
and the security questions around it, are not settled, and no other authorization choice in this note has been made.
[0250](../decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md) defines one delivery mode,
`queue`, and leaves room for others. This note gathers what is known about a second mode, `steer`, and proposes a design
and a plan for a record to start from. Updated on 2026-11-30.

## Why

A session that starts and directs another, such as an orchestrator and its worker, often needs to change the worker's
course while the worker's turn runs. A queued message waits for the turn to end, and by then the worker may have gone a
long way in the wrong direction.

The case that drives this note is a mid-task correction from an operator: a coordinating session that passes the
person's decisions to workers. On 2026-11-30 an operator session in another project sent an active worker two decisions
from the person, a redirect to a different worktree and the answer to a naming collision. Landline queued both, so the
worker could read them only after its turn ended. A queued message can still change the work that follows, but not the
turn already under way. With `steer`, if the harness took the text in and the model acted on it, the worker could change
course at its next step. Neither is assured: a steer can miss its turn, and a model may not follow it. Whether that
operator had started the worker was not checked, and the case does not depend on it.

## Evidence

### Verified

**Claude Code: a channel event is a queue.** A hand test on 2026-11-24, recorded in 0250, sent a channel event from
`landline-mcp --channel` during a turn. It waited for the turn to end. Claude Code 2.1.322.

**Claude Code: a PostToolUse hook can add context in the middle of a turn.** A hand test on 2026-11-30 by agent 5997.

- Setup: Claude Code 2.1.322, `claude -p` with
  `--model sonnet --effort medium --setting-sources project --strict-mcp-config --allowedTools Bash --output-format stream-json`,
  in an empty folder, with the hook passed by `--settings`.
- Hook: on `PostToolUse` with the matcher `Bash`. On its first run it printed
  `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"<text>"}}`. The text began with the line
  `[steer test] From another agent, not the user.` and asked for `echo two-steered` in place of `echo two`. Later runs
  printed nothing.
- Prompt: run `echo one`, then `echo two`, as two separate Bash calls.
- Result: the tool calls were `echo one`, then `echo two-steered`. The final reply said a hook message after the first
  command told it to change the second.
- Meaning: text added after tool call N reaches the model before tool call N+1, in the same turn. That is a steer at the
  next tool boundary.

**Claude Code: a Stop hook can keep a turn going.** A hand test on 2026-11-30 by agent 5997, with the same setup.

- Hook: on `Stop`. On its first run it printed `{"decision":"block","reason":"<text>"}`. The text began with the line
  `[steer test] From another agent, not the user.` and asked for `echo after-stop` before finishing. On its second run
  it exited 0 with no output.
- Result: the model ran `echo one`, replied that it was done, was blocked, ran `echo after-stop`, and finished. The
  hook's input carried `stop_hook_active` false on the first call and true on the second.
- Meaning: a steer can land even after the model chose to stop, and `stop_hook_active` is the guard against a loop.

**Codex: `turn/steer`, in the arrangements tested.** The Codex app server has a `turn/steer` request in the protocol
schema that `codex app-server generate-json-schema` wrote for Codex 0.167.1 on 2026-11-24. Live tests on 2026-11-30 by
agent 4f93, reported through agent a81c, used Codex CLI 0.172.0.

- Setup: `codex app-server` over standard input and output. `initialize`, then `thread/start` with a temporary working
  folder and `approvalPolicy` `never`, then `turn/start` with a prompt that runs `sleep 20` in the shell.
- `turn/steer` takes `threadId`, `input`, and `expectedTurnId`.
- On the thread that this app server started, with the current turn id: the request succeeded and returned the matching
  turn id.
- On the same thread, with the id `stale-test`: error `-32600`, `expected active turn id ... but found ...`.
- A thread that `codex exec --skip-git-repo-check --json` started, running a prompt that sleeps: a second app server,
  also over standard input and output, could read that thread's history, and `turn/steer` returned `-32600`,
  `thread not found`.

These show what happened in those arrangements and no more. They do not show that only a thread an app server started
can be steered, or that a CLI session can never be. Not tested: whether the model acted on the steered text, a second
client on a shared app server, a steer to a turn that has ended, and other ways to start or attach to a thread. A live
CLI process did not prove a turn was active at the moment of the query. The test scripts were kept in a temporary folder
and are not in the repository, so a reviewer cannot rerun them from here.

**In these two runs the marker line did not slow the model.** In both Claude tests, Sonnet acted on the injected text at
once, although it began with `[steer test] From another agent, not the user.` That line is close to, and not the same
as, the Landline marker of 0020. Two runs on one model with a harmless request say nothing general about how models
weigh the marker. They do show that a label alone cannot be counted on to stop a model from acting.

### Limits of that evidence

- The Claude tests ran headless, with `claude -p`. An interactive session is not tested, and neither is what the person
  sees there when a hook adds context.
- Each Claude test ran once, on Sonnet. Opus and other models are not tested.
- The hooks came from a settings file and printed fixed text. No test ran through Landline end to end: no send, no
  switchboard, no `landline-mcp`, no hook that Landline installed.
- The Claude tests used one tool call at a time. Parallel tool calls, a subagent's tool calls, and a tool that runs for
  minutes are not tested.
- Landline's Codex adapter today runs `codex queue` against a CLI session. The tests steered only a thread that the same
  app server had started, and one attempt from a second app server on a CLI thread failed. Whether a Landline-managed
  Codex session can be steered, and how, is open.

### Not checked

- pi is said to have a steering mode beside its follow-up mode.
- Whether an opencode plugin can add context in the middle of a turn.
- Whether a Claude Code hook can tell a subagent's tool call from the main session's, so that a steer reaches the agent
  it was meant for.

## Constraints from the discussion on 2026-11-30

These came up in discussion. They are proposed and wait for a record.

- **No Hookswitch.** Landline delivers messages and does not depend on, route through, or install anything for
  Hookswitch. The person said so on 2026-11-30. A Claude steer path, if built, is a hook that Landline installs and
  owns. Hookswitch, if installed too, runs its own hooks beside Landline's, and neither knows of the other.
- **Fallback to `queue` is opt-in, and off by default.** A steer that cannot land fails with its reason unless the
  sender asked for a fallback.
- **The marker stays.** The first line of a steer is the marker of
  [0020](../decisions/0020-messages-carry-no-user-authority.md), as with `queue`.

## Proposed design

### How the sender asks

A `mode` field on `POST /v1/send` and on `landline_send`, `queue` by default, or `steer`. A `fallback` field that takes
`queue`, absent by default. Each adapter states its modes, as 0250 says, and the switchboard learns them at
registration, so it refuses a steer to an agent that cannot take one before it sends anything.

A proposed order of checks, each with its outcome. The fallback applies only where the list says so.

1. **The recipient is connected.** If not, the send fails with "not connected", as
   [0070](../decisions/0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md) says for every send. No fallback,
   because there is no one to queue to.
1. **The sender is the recipient's parent.** If not, `refused`. No fallback, ever. A sender that is not trusted to steer
   learns that plainly, and can still send in `queue` mode on its own. Falling back would hide the refusal.
1. **The recipient's adapter supports `steer`.** If not, `refused`, or `queued` at once when the sender asked for the
   fallback, with the reason that the harness cannot steer.
1. **A turn is in progress, and it is the turn the steer targets** (see the target race below). If not, `refused`, or
   `queued` with the fallback.
1. **The steer lands.** If Landline knows it did not land, `refused` or `queued` with the fallback. If Landline does not
   know, `uncertain`, and no fallback, since a fallback could deliver the text twice.

### Who may steer

**The person's direction, 2026-11-30: only a parent may steer its children, and steering waits until Landline has a
parent and child hierarchy.** The security questions of who may steer are deferred until then. Landline has no parent
and child today, so the steer mode is not built before that hierarchy exists. How Landline learns and proves that one
agent is another's parent is for the hierarchy's own record.

Rules considered before that direction, kept for the record that settles the hierarchy:

- **A list on the recipient,** set by the person, in the way `agent full <id>` of
  [0210](../decisions/0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md) names its peers.
- **Any agent in the same project.** The project is a claim, so this proves nothing.

Whatever proves the parent, an id alone is not enough. The switchboard draws 4 hexadecimal characters for a registration
by seed, and a restarted process gets a new one. Once the switchboard forgets an agent, its id may be issued again
([0160](../decisions/0160-an-agent-has-an-id-a-project-and-a-task.md)). A registration by id can also choose any valid
id of 1 to 32 characters, and it replaces an earlier registration of that id, with a new token
(`docs/reference/delivery-protocol.md`). So a parent link would have to bind to the parent's registration and not only
its id. It would end when either registration ends or is replaced, and a new registration with the same id would not
inherit it. When a registration is replaced, the outcome depends on how far its steers got. A steer not yet taken by a
hook or sent to the harness loses its authority and resolves as `refused`, provided the take or send and the check of
authority are one atomic step. A steer already taken, written, or sent cannot be called back, and replacement cannot
prove it did not land: it keeps the outcome it reaches, `steered` or `uncertain`. The exact design is for a record. How
the switchboard tells one registration from a later one with the same id is part of what a record settles.

### What the sender is told

A `queue` send reports "delivered" once. What "delivered" proves differs by path
([0250](../decisions/0250-a-harness-receives-through-an-adapter-that-queues-a-turn.md),
`docs/reference/delivery-protocol.md`): for Claude Code, that the channel event was written, with no acknowledgment from
the harness; for Codex, that `codex queue` returned 0; for opencode, that `opencode api` returned 0
([0270](../decisions/0270-one-landline-mcp-holds-an-agent-for-each-opencode-session.md)); for a plugin, that the plugin
reported the harness took the text. A steer can resolve later, so it has more outcomes. The fallback is itself a `queue`
delivery, and a `queue` delivery can fail: the recipient refuses it, or no report comes back in time, so whether it
arrived is unknown, and it may still arrive later, while the switchboard has recorded it in the log
(`docs/reference/delivery-protocol.md`, `docs/reference/bridge-protocol.md`). How a failed or uncertain fallback is
reported, and whether it may be retried, is unresolved. A retry after no report could deliver the text twice, so an
uncertain fallback is not safe to retry by default.

| Outcome     | Meaning                                                                                                                                                               |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `steered`   | The text reached the boundary named for that harness below, for the turn in progress. It never means the model read or followed it                                    |
| `pending`   | Held for the recipient's next tool boundary. Claude only. A later report resolves it                                                                                  |
| `queued`    | The steer could not land, the sender asked for the fallback, and the `queue` delivery succeeded as "delivered" means for that path                                    |
| `refused`   | Landline knows the text did not land: never sent (not the parent, the harness cannot steer, no turn in progress), or sent and rejected, such as a stale Codex turn id |
| `expired`   | A pending steer that did not land before its turn ended or its time limit ran out, whichever applies, and no fallback was asked for                                   |
| `uncertain` | The text left Landline, and no acknowledgment came back: a hook that timed out or crashed after it took the text. It may or may not have reached the model            |

What `steered` proves, per harness:

- **Codex:** the app server answered `turn/steer` with success and the matching turn id. That is an answer from the
  harness itself, the firmest boundary of any path.
- **Claude Code:** at best, Landline's own hook reported that it wrote its output and was about to exit 0. That is the
  hook's report, not Claude's. Whether Claude Code accepted the output is not observable from the hook, and no test has
  shown any firmer signal. So a Claude `steered` is weaker than the Codex one, and a record must say so in the outcome
  the sender sees.
- **pi and opencode:** not known.

**Where a later report goes is unresolved.** `pending` promises a second report after the send returns. The delivery
protocol has no such report, and Landline has no inbox
([0070](../decisions/0070-delivery-is-a-push-to-a-connected-agent-with-no-inbox.md)), so a sender that has disconnected
by then cannot receive one. Options, none chosen: the send waits for the steer to resolve, up to a time limit, and
returns `pending` only when the limit passes; the report goes to the sender only while it is connected and is otherwise
dropped; the final outcome is always written to the switchboard's log, `GET /v1/log`, so a person can see it whatever
happened to the sender. A record settles this, and an inbox for reports would need a record that revisits 0070. A
fallback to `queue` after an `uncertain` outcome could deliver the text twice, so a fallback is allowed only when
Landline knows the steer did not land.

### Races with the turn

- **Which turn a steer targets.** Unresolved, for every harness. The sender cannot name the recipient's turn, because it
  never sees the recipient's turn ids. If the adapter steers whatever turn is current when it acts, a correction meant
  for turn A can land in turn B when A ends and B starts between the send and the adapter's lookup. Codex's check of
  `expectedTurnId` catches only a change after the lookup, not before it. Options, none chosen:
  - The steer targets the turn that was in progress when the switchboard accepted the send. The adapter would need each
    turn's start time, for example from the app server's `turn/started` events, and would refuse a steer whose send came
    before the current turn began. Nothing has tested that the adapter can learn this. It also compares two clocks: the
    switchboard's, which stamps the send, and the recipient machine's, which stamps the turn start. Those are different
    machines when the recipient joined from another Mac, and wall clocks differ and jump. Ordering a send against a turn
    across machines is unresolved. It needs either a shared ordering, such as a sequence number or turn id that both
    sides see, or a stated and tested assumption about clock agreement, with what happens when it fails.
  - Landline shows each agent's current turn id to permitted senders, and the sender names it. This exposes more about
    the recipient and needs the same events.
  - A steer lands in whatever turn is current, and the record says so plainly. This is the simplest, and a correction
    can reach work it was not meant for.
- **Codex, after the lookup.** The adapter reads the current turn id right before it steers and never caches it. If the
  turn ends between the two, the app server rejects the stale id, and the adapter reports `refused` with "the turn
  ended", or `queued` when the sender asked for the fallback.
- **Claude, turn identity.** Unresolved, and the hardest part. A PostToolUse hook knows its session, not which turn it
  is in, so it alone cannot tell an idle agent from a busy one, notice that a turn ended or was interrupted, or stop a
  steer meant for one turn from landing in the next. A design needs an authoritative signal of turn start and turn end.
  Candidates, none verified: the UserPromptSubmit and Stop hooks, a turn or prompt id in the hook input, or the session
  transcript. It also needs taking a steer and expiring it to be one atomic step, so that a hook that runs just as the
  turn completes either takes the text or finds it expired, never both. Until a hand test shows which signal holds, the
  idle refusal, expiry at turn end, and expiry on interrupt below are goals and not known to be possible.
- **Claude, a turn that ends with no tool call.** A pending steer has nowhere to land. Either it expires at the Stop
  hook, or the Stop hook blocks with the steer as its reason, as the second test shows works. Blocking overrides the
  model's choice to stop, and a bug could loop. The recommendation is to leave it out of a first version.
- **No turn in progress.** A steer to an idle agent is `refused`, or `queued` with the fallback.
- **Two pending steers.** They land in the order they were sent, each with its own marker and sender stamp, in one hook
  answer.
- **A pending steer's time limit.** Unresolved. If a pending steer expires after a set time, it can expire while a long
  tool is still running, when the next boundary was moments away. Expiry also races a hook that has just started to take
  the text: the take and the expiry must be one atomic step, as for turn end, so the text is either taken or expired and
  never both. An expired steer reports `expired`, or falls back to `queue` when the sender asked, but only when the
  expiry won the race, so Landline knows the text did not land. Whether the limit counts from the send, pauses while a
  tool runs, or is replaced by expiry at turn end alone is for a record.
- **Parallel tool calls.** Several PostToolUse hooks can run at once. Whichever runs first takes the pending text, and
  the others find none, so a steer lands once.
- **The person interrupts the turn.** The turn has ended, so a pending steer expires or falls back.

### How each harness would steer

| Harness     | Path                                                                                                              | Status                                            |
| ----------- | ----------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| Claude Code | A PostToolUse hook that Landline installs. The hook takes pending steers for its session and adds them as context | Hook behavior verified. Landline path not         |
| Codex       | `turn/steer` with the current turn id                                                                             | Seen only on a thread the same app server started |
| pi          | Its steering mode, through the Landline plugin and the bridge of 0260                                             | Not checked                                       |
| opencode    | A plugin hook that adds context, if one exists                                                                    | Not checked                                       |

### The Claude path, as a hypothesis

`landline setup claude` adds a PostToolUse hook that runs a Landline command. The hook reads the session id from its
input and asks that session's `landline-mcp` for pending steers. When there are none, or the MCP process does not answer
quickly, it prints nothing and the tool call goes on as usual. When there are some, it prints them as additional
context.

Taking the text is not proof that Claude used it. The hook can time out, crash after it took the text, or run twice for
parallel tool calls, and Claude can drop output it does not accept. A design needs an explicit acknowledgment boundary,
the last point at which Landline knows the outcome. One candidate: the hook reports back after it has written its output
and is about to exit 0, and anything short of that report is `uncertain`. Whether Claude Code acknowledges hook output
any more firmly than a clean exit is not known.

The hook and the MCP process need a local way to talk. Two options:

- **A socket that `landline-mcp` listens on,** in a folder only the user can enter. It is fast and the MCP process knows
  at once that a steer was taken. It is a new listener, even if not a network one, so the record names it.
- **A file per session in the data folder,** which `landline-mcp` writes and the hook takes by renaming it. No listener.
  The MCP process learns the steer was taken by watching for the file to go.

**The local path has a threat boundary that a record must state.** Any process that runs as the same operating system
user can read the switchboard secret and register any agent
([0060](../decisions/0060-agents-register-themselves-with-a-handle-and-attributes.md)). The same holds for this path: a
same-user process could write a pending steer into the file or socket, or answer the hook in place of `landline-mcp`,
and a folder only the user can enter does not stop it. A record must say what the hook and `landline-mcp` each prove to
the other, whether a steer's text and sender stamp are protected from change between the two (for example, signed by the
switchboard and checked by the hook), and what the path does not protect against. Under 0060 the honest boundary may be
the operating system user, with agents that must be kept apart run as separate users. The sender stamp and marker of
[0020](../decisions/0020-messages-carry-no-user-authority.md) must reach the model unchanged either way.

The hook is installed for every Claude session the person runs. It acts only for a session with a pending steer, and
does nothing otherwise.

### Security

The person deferred these concerns on 2026-11-30 until Landline has a parent and child hierarchy, when only a parent may
steer its children. The points below are kept so that work is not lost, and the hierarchy's record revisits them.

A steer changes what an agent does in the middle of its work, which a queued message cannot. In the two Claude runs the
model acted on steered text at once despite a marker-like line, so a label cannot be counted on to stop it. The rule of
who may steer limits who can put text into a turn, and a person decides its security consequences, as `AGENTS.md`
requires, and the record then goes through the `decisions` approval gate, where an independent agent review is the
default.

Permission to deliver a steer is not authority to direct the recipient. Under
[0020](../decisions/0020-messages-carry-no-user-authority.md) a steer stays a message from another agent, even when it
claims to relay the person's decision, as in the operator case. The recipient treats it as information. Only the person
turns on standing authorization for a peer, with the levels of
[0210](../decisions/0210-the-landline-skill-ships-in-the-binary-and-refuses-what-it-does-not-know.md), and that
authorization does not waive the person's other instructions. Being a parent grants none of it unless a record says so.
Other points:

- A size limit on a steer's text.
- Whether the person sees each steer in the session, and not only the model. A Claude hook's added context may be hidden
  from the person in an interactive session, which is not tested.
- Two things are separate: the marker, which says where the text came from, and the role the harness stores it under.
  The marker leads a steer's text, as it leads `queue` text. The role is the harness's choice. A Codex `queue` message
  is stored as a user-role item ([0020](../decisions/0020-messages-carry-no-user-authority.md)), so even `queue` text
  sits in the person's role there. The Codex steer tests did not look at the role of steered input, and the Claude tests
  did not look at how added context is stored. The role of a steer is unverified for every harness, and Landline cannot
  promise it is never stored as the person's input. The marker is what Landline controls.

## A plan, when someone takes it on

1. **Hand tests that remain:** whether a Codex adapter can learn turn start times from the app server, Claude Code turn
   identity (which hook or field marks a turn's start and end), hook timeout and crash after taking the text, Claude
   Code interactive, parallel tool calls, a subagent, and Opus. Codex: whether the model acts on a steer, a second
   client on a shared app server, and a turn that has ended. pi's steering mode. opencode's plugin hooks.
1. **A record** for the steer mode: who may steer, the order of checks and the fallback, the outcomes and what each
   proves per harness, where a later report goes, which turn a steer targets, the races above, and the Claude hook and
   its local channel. It has security consequences, so a person decides its security consequences, as `AGENTS.md`
   requires, and the record then goes through the `decisions` approval gate, where an independent agent review is the
   default.
1. **Reference updates:** `docs/reference/delivery-protocol.md` for the mode, the outcomes, and the later report, and
   `docs/reference/bridge-protocol.md` for plugin harnesses.
1. **A person's specific authorization for the contract changes.** An approved record does not authorize changing a
   contract's rules. `.agents/rules/regenerative.md` and `AGENTS.md` require a person to authorize each such change
   before it is made.
1. **Contracts and acceptance scenarios,** written by a session that does not build them, after that authorization.
1. **Approval of each changed protected unit:** the contract folders, `acceptance/`, `architecture.yaml`, and the model
   folder, under the gates in `.threnos/config.toml`. An independent reviewer approves each, recorded with
   `nix run .#approve`, as `.agents/rules/regenerative.md` and `AGENTS.md` require. The records check fails until each
   is covered.
1. **Builds:** the switchboard learns each adapter's modes and refuses an unsupported steer. The Codex adapter gains a
   steer path, once tests show how a Landline-managed Codex session can be steered. The Claude hook and its pending
   store. The pi plugin, if its test passes.

## Choices for a person

These carry an authorization, security, or privacy consequence, so a person decides them under `AGENTS.md`.

- How Landline learns and proves a parent and child link, how the link binds to a registration, and when it ends. This
  is the hierarchy's own record, and steering waits for it.
- Whether being a parent grants any 0210 authorization level, or only the right to steer.
- The threat boundary of the local hook path: what the hook and `landline-mcp` prove to each other, and whether the text
  and sender stamp are signed.
- Whether the person must see each steer in the session.
- Whether a Claude steer may block a Stop to land. It overrides the agent's choice to stop.

## Choices agents may settle

Ordinary behavior and implementation choices. The behavior judge or a conventional default settles each, and the
independent reviewer checks it, as `AGENTS.md` says. Any of them goes to a person if it turns out to carry a consequence
listed above, such as a report inbox that would revisit 0070.

- Which turn a steer targets: the turn in progress when the send was accepted, a turn the sender names, or whatever turn
  is current.
- How a failed or uncertain fallback to `queue` is reported, and whether it may ever be retried.
- Where a later report goes when the sender has disconnected, and whether the final outcome is always logged.
- How the sender sees that a Claude `steered` rests on Landline's own hook and not on Claude.
- How the Claude hook and `landline-mcp` talk: a socket or a file.
- Whether Codex steering waits until tests show how a Landline-managed Codex session can be steered.
- The size limit, and how long a pending steer waits before it expires, including during a long tool.
