# fix(status): leave working when a Claude Code turn is interrupted

## Problem

Esc in a working Claude Code session stops the turn: the screen shows "Interrupted · What should Claude do instead?" over an empty prompt, and the agent waits for direction. Claude Code (2.1.332) writes the interrupt to the transcript (`[Request interrupted by user…]`) but runs no Stop hook and writes no end-of-turn records (`stop_hook_summary`, `turn_duration`). agent-manager's status stays `working` until the next prompt, so every client shows a busy session that is in fact waiting on its user. Background subagents and shells it started keep running, which is expected.

## Proposal

When a Claude session reads `working` and its transcript's last conversation record (after queue operations, request copies and other bookkeeping) is the interrupt notice, report `idle`, or a new `interrupted` status, until the next prompt or notification starts a turn. The transcript is already followed for activity, so this needs no screen reading.

## Coverage

Claude Code only; other CLIs keep their current status handling.

## Tests

- A turn interrupted during a tool call, and one interrupted while the reply streams, leave `working`.
- Bookkeeping records written after the interrupt do not undo it.
- The next prompt, or a task notification that starts a turn, returns the session to `working`.

Agent Desk does this on its side today (`internal/hub/interrupted.go`), showing such a session as interrupted.
