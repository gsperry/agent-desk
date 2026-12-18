# Transcript samples

Real Claude Code transcripts, anonymized with `go run ./tools/anonymize`. Structure, keys, ids, timestamps, versions, built-in tool names and the tags the parser reads are kept; MCP tool names keep only their `mcp__server__tool` shape. Other letters are replaced with filler of the same case. Request payload records (`api-request*`) are cut to the first three.

| File | Claude Code versions | Records | Source |
| --- | --- | --- | --- |
| `session-a.jsonl` | 2.1.312, 2.1.319 | 516 | A complete short session with edits, Bash, AskUserQuestion and subagents |
| `session-b.jsonl` | 2.1.319 | 600 | The first 600 records of a session that compacts early |
| `probe.jsonl` | 2.1.322 | 64 | The Phase 0 probe: agent-manager preamble, multi-line and long prompts, AskUserQuestion answered by a typed prompt |
| `bash-edit-diff.jsonl` | 2.1.322 | 2 | A Bash call that changed three files: its result carries `bashEditDiff` with per-file hunks |
| `peer-handback.jsonl` | 2.1.319 | 1 | A background subagent's report delivered as a peer message: `origin.kind` is `peer` with `handback`, `handbackReportText`, `name` and `senderTaskId` |
| `mid-turn-message.jsonl` | 2.1.325 | 1 | A message typed to a running subagent: a meta user record wrapping the text in Claude Code's "sent a new message while you were working" note |
| `pasted-content.jsonl` | 2.1.331 | 1 | A multi-line reply typed into the pane: the text arrives wrapped in `<pasted_content id="…">…</pasted_content id="…">`; made-up words |
| `agent-color.jsonl` | 2.1.332 | 5 | `/color cyan` and the record it writes, the session's prompt bar color; made-up ids |
| `bash-mode.jsonl` | 2.1.332 | 6 | Two `!` commands (bash mode) and the replies: `<bash-input>` keeps the space typed after `!`, and a failing command's output is all in `<bash-stderr>` with `<bash-stdout>` empty |
| `api-request-route.jsonl` | 2.1.337 | 2 | The `api-request-route` record written with each model request: `provider` and `credential` only; made-up ids, and the second record's values made up to show another provider |
| `call-started.jsonl` | 2.1.351 | 3 | A Bash call with the `call-started` record written beside it: `toolUseId`, `name` and `input` repeat the assistant record's `tool_use` block, plus `promptUuid` and `lastRowUuid`; written just before the assistant record, for some tool calls only; made-up ids, command and output |
| `fork-context-ref.jsonl` | 2.1.337 | 2 | A forked subagent's transcript opening: the `fork-context-ref` record (`agentId`, `parentSessionId`, `parentLastUuid`, `contextLength`) and the fork's first reply; hand-written from the real shape, made-up ids and text |
| `edge-cases.jsonl` | n/a | 14 | Hand-written malformed and unknown records, two of them shaped like bookkeeping (no uuid, no message) |

Add a sample when Claude Code introduces a record shape the parser does not know, and record its version here.
