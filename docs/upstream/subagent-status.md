# fix(status): keep waiting while a background subagent works

## Problem

The status hooks write one file per session: `PreToolUse` and `PostToolUse` write `working`, `Notification` writes `waiting`. Claude Code runs a background subagent's hooks in the session's own process, with the same `AGENT_MANAGER_STATUS_FILE`. When the main thread stops at a permission prompt or an AskUserQuestion while a subagent it started keeps working, the subagent's next tool call writes `working` over `waiting`. The session then reads `working` for as long as the question stays up, often minutes, and every client shows a busy session that is in fact waiting on its user. Seen on Claude Code 2.1.351.

The screen rules can miss it the other way too: with the hook file reading `working` and an AskUserQuestion on screen, `snapshot --json` reported `finished`, likely from an earlier turn's "done" line still in view (2.1.353).

## Proposal

Let the pane rules that already refine the hook value take precedence in this case: whatever the hook or other rules say, when the screen ends in a dialog (numbered options with a `❯` cursor above a footer such as `esc to cancel`, matched in any case), report `waiting`. A dialog at the bottom of the screen outranks a "done" line above it.

A narrower alternative, if Claude Code's hook input names the subagent an event came from on the target version: skip `PreToolUse` and `PostToolUse` events from subagents in the generated hook commands, so only the main thread writes `working`.

## Coverage

Claude Code. Other CLIs keep their current status handling.

## Tests

- A permission prompt raised while a background subagent runs tool calls reads `waiting` until it is answered.
- An AskUserQuestion in the same situation reads `waiting`.
- A session working with no dialog on screen still reads `working`.
- An AskUserQuestion below an earlier turn's "done" line reads `waiting`, not `finished`.

Agent Desk does this on its side today: while the transcript has a main-thread tool call with no result, it reads the screen of a running session reported as anything but `waiting` or `starting`, at most every 2 s, and shows it as waiting when a question is up (`internal/hub/asking.go`).
