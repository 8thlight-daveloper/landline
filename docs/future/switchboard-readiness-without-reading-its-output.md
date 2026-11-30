# Moving the switchboard to another host

A direction and not a decision. Nothing here is built, and no record depends on it. Set down on 2026-11-24. The first
part of this note, a readiness channel between `up` and the switchboard, was built as
[0290](../decisions/0290-server-up-learns-that-the-switchboard-listens-from-a-pipe-and-not-from-its-output.md).

[0200](../decisions/0200-a-machine-joins-with-an-invite-code-and-a-keypair-that-outlasts-secret-rotation.md) refuses
`join --code` in a home that has run a switchboard. A person who wanted to move the switchboard to another host without
downtime might have used such a join to hold a key for the old switchboard while setting up the new one. Nobody has
needed that yet. A record that supports moving a switchboard would decide how.
