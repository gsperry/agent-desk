# Agent Desk

A local GUI for reading and driving the agent sessions that [agent-manager](https://github.com/YoanWai/agent-manager) runs.

Website: [agent-desk.app](https://agent-desk.app)

agent-manager stays the session engine: every agent runs in its tmux server, and closing Agent Desk leaves them all running. Agent Desk is the viewing and talking surface: transcripts rendered as documents, a proper composer, and notifications when a session needs you.

Agent Desk is an independent project. It is not affiliated with or endorsed by the agent-manager authors or Anthropic.

![A session rendered in Agent Desk: the sidebar groups sessions by project with live status, and the transcript reads as a document](docs/screenshot.png)

The screenshot shows anonymized fixture data (`make screenshot`).

Status: early. Built and used on macOS (Apple Silicon); CI also builds and tests on Linux. The design and milestones are in [docs/plan.md](docs/plan.md).

## Prerequisites

- [agent-manager](https://github.com/YoanWai/agent-manager) 0.48 or later, with tmux
- [Claude Code](https://docs.anthropic.com/en/docs/claude-code)
- Go 1.27 and Node 24 or later, to build

## Install

### macOS app

```sh
brew install --cask gsperry/tap/agent-desk-app
```

Signed and notarized, for Apple silicon and Intel, macOS 13 or later. Homebrew adds the tap, trusts the cask you name and installs agent-manager and tmux with it; `brew upgrade --cask agent-desk-app` updates it. An older Homebrew may ask you to run `brew trust --cask gsperry/tap/agent-desk-app` first. Or download `Agent-Desk_<version>_macos.zip` from the [releases](https://github.com/gsperry/agent-desk/releases).

It is Agent Desk in its own window, with native notifications, a count of sessions that need you on the dock icon and in the menu bar, and Control-Option-A to bring it forward. Closing the window hides it; quit from the menu bar or with ⌘Q, which leaves every agent running. Its server logs to `~/Library/Logs/Agent Desk/server.log`. Settings → Desktop app → "Start at login, in the background" keeps remote access and notifications running after a restart.

### Command (macOS or Linux)

```sh
brew install gsperry/tap/agent-desk
agent-desk          # opens Agent Desk in your browser
agent-desk --demo   # or try it on made-up sessions
```

It installs agent-manager and tmux with it; `brew upgrade` updates it. The [releases](https://github.com/gsperry/agent-desk/releases) also have the command for each platform as a tarball, with checksums. Run either the app or `agent-desk`; if both run, remote access moves to whichever is left when the other stops.

### From source

```sh
git clone https://github.com/gsperry/agent-desk
cd agent-desk
make build
install -m 0755 bin/agent-desk ~/.local/bin/agent-desk   # or any directory on your PATH
```

To update a source build, pull and repeat the last two commands. `make desktop` builds the app as `desktop/target/release/bundle/macos/Agent Desk.app` (it needs Rust and the Tauri CLI: `cargo install tauri-cli --version "^2"`).

## Run

```sh
agent-desk
```

It opens Agent Desk in your browser. The link carries a token that changes on every start; the terminal prints it too, in case the browser does not open. Closing the terminal stops Agent Desk and leaves every agent running.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--port` | `7317` | Port on 127.0.0.1. A busy port falls back to a free one. |
| `--no-open` | off | Print the URL without opening a browser. |
| `--demo` | off | Try Agent Desk on made-up sessions, on port 7319. |

### Try it first

```sh
agent-desk --demo
```

opens Agent Desk on made-up sessions: no agent-manager, tmux or Claude Code needed, and nothing real is read or changed. Answer the waiting session and watch it carry on; a reply gets a note that this is a demo. Remote access is off. The sessions live in a temporary folder that is deleted when you stop it. With the Mac app installed, the same command is inside it: `"/Applications/Agent Desk.app/Contents/MacOS/agent-desk" --demo`.

### First run

On first start, Agent Desk opens a setup checklist. Settings › Setup checklist opens it again later.

1. **Programs:** checks that `agent-manager`, `tmux` and `claude` are on PATH and says how to install any that are missing.
2. **Manager:** checks that agent-manager is running (its TUI or `agent-manager serve`), with a button to start it in the background. Statuses are frozen until it runs.
3. **CLIs:** choose the CLIs new sessions offer and the default one. They are saved with `agent-manager settings set` (`hidden_tools` and `default_tool`), so agent-manager's own pickers offer the same.
4. **Your sessions:** every session agent-manager knows appears on its own; there is nothing to import. Conversations started with a plain `claude` are listed under All conversations, and the checklist shows the newest with a Resume button that continues one as an agent-manager session in its directory. Quit the original `claude` first.
5. **Optional:** notifications, Start at login in the desktop app, and a pointer to remote access.

The checklist is not offered to remote devices.

## Oversight

- **Overview:** the home screen (click "Agent Desk" in the sidebar) shows a card per session: what it is doing now, its last reply and your last prompt, context use, and when it last changed. Sessions that need you come first.
- **Subagents:** each subagent a conversation spawned has its own page (`/s/<session>/agents/<id>`): what it was asked, every step live while it runs with the live activity row, the subagents it started in turn, and a link back to its session. The open session's subagents are nested under it in the sidebar, running first; the Agents button lists them all; Agent tool calls link to theirs. An overview card counts the subagents working now. A running subagent's page has a message box: Agent Desk opens Claude Code's agent list under the prompt (Down), selects the subagent, shows it (Enter), confirms the rule above its prompt names it, types the message through `agent-manager type`, and brings the screen back to main. Claude Code queues the message and the subagent reads it at its next step. Stop, after you confirm, stops a running subagent as `x` does in that list: Agent Desk first confirms which row it is by showing it, then selects that row from main and presses `x` only while the list offers "x to stop". Its work so far stays, and the main agent is told it was stopped. Each step reads the screen again and stops if it is not as expected; Escape, which interrupts a shown subagent, is never pressed.
- **Order and folding:** the sidebar lists sessions and groups in agent-manager's own order, the one you set there with its reorder keys, so a row stays where you put it when its status changes. Settings → Session order switches to needs-you first, which moves rows as statuses do. Click a group heading to fold it: it shows a count and its needs-you badge, keeps the session you have open, is remembered between visits, and the Needs you filter shows everything regardless. Reordering from Agent Desk waits on an agent-manager command ([docs/upstream/reorder.md](docs/upstream/reorder.md)).
- **Since you last looked:** sidebar rows with new activity get a dot, and opening the session shows a divider before what arrived since your last visit.
- **System stats:** above the sidebar's footer, CPU load, memory, swap and free space on each disk holding your home or a session's directory, refreshed every 5 s. A row turns amber or red past its limit: load above the core count, macOS memory pressure (or little memory left on Linux), swap above a quarter of memory, a disk under 10% or 20 GB free, whichever is smaller (red under 5% or 5 GB). With notifications on, a nearly full disk or critical memory sends one notification until it recovers. Read from the kernel; no command runs. Settings turns the block off.
- **Context meter:** the session header shows how much context the latest turn used and, once that model has auto-compacted in a transcript Agent Desk has read, how close it is to compacting again.
- **Model and effort:** the session header shows the model and effort level of the latest turn, such as `opus-5-5 · high`. Claude Code writes both to the transcript, so a version that stops recording the effort shows only the model.
- **Change model and effort:** ⋯ → Model and effort… on a running Claude Code session that is idle at its prompt. Agent Desk opens Claude Code's own `/model` picker, reads the models and effort levels it offers (so the list is always this Claude Code's), and applies your choice with the picker's "use this session only" key, never Enter, so your Claude Code defaults are not changed. While the conversation is cached for the current model, Claude Code asks you to confirm a switch because the next response uses more tokens; that question appears in the session for you to answer. Reading the choices types `/model` and closes the picker with Escape, which leaves two short lines in the transcript.

## Review and steer

- **Changes:** the Changes button shows the session's git changes, uncommitted or since its branch left the default branch. Click a diff line to comment; Send review sends all comments as one numbered prompt. Git runs read-only with external diff tools, text converters, the repository's filter drivers, hooks and fsmonitor disabled, so a repository's config cannot make it run commands.
- **Shared files:** ⚠ on a sidebar row and in the session header means another live session wrote the same file in the last six hours.
- **Activity filter:** above the transcript, show all activity, only shell commands, only file changes, or only errors. Risky shell commands (recursive deletes, force pushes, hard resets, `sudo` and others) carry a warning badge.
- **Snippets:** the composer's ⋯ menu inserts a saved reply, or type `/name` and press Tab. Edit them in Settings; `{session}`, `{branch}`, `{project}` and `{directory}` are filled in.
- **Images:** paste an image into the composer. It is saved owner-only under your user cache directory, its path is inserted for the agent to read, and it is removed after seven days.

## History and insight

- **All conversations** (sidebar footer): every Claude Code conversation on disk, not only those agent-manager runs, newest first with title, directory and branch. Filter by any of them, and open one read-only in the normal viewer.
- **Resume:** a past conversation no session holds can be reopened as a new agent-manager session (`agent-manager spawn --resume`), in the directory it was saved in. One a session already holds links to that session instead.
- **Export:** the Export button in a session or conversation downloads it as Markdown: prompts and replies in full, tool calls one line each, failed tool output in short. Thinking is left out.
- **Templates:** "Save as template" in the new session form keeps its CLI, directory, group, worktree, prompt, model and effort; pick one at the top of the form next time. Remove them in Settings.
- **Pins and notes:** pin a prompt or reply with the pin beside it, and keep a note per conversation in the Notes panel. Both stay in this browser.
- **Usage** (sidebar footer): tokens, replies, agent working time and time waiting on you, by day, model, project and conversation, subagents included. Cost is what Claude Code reported, at list price, which can differ from what your provider bills.

## Replying

Each session has a composer under its transcript. Enter sends through `agent-manager type`, as in Claude Code; Cmd+Enter, Ctrl+Enter or Shift+Enter adds a line. On a phone, Return adds a line and the Send button sends. Drafts are kept per session.

Type `/` to autocomplete: Claude Code's built-in commands, your and the project's custom commands and skills, enabled plugins' commands and skills, and your snippets. Arrow keys move, Tab or Enter picks, Esc closes. A slash command is sent as typed and runs as it would in the terminal.

A reply is refused, with the reason, when it would land somewhere other than the agent's prompt: a question, permission prompt or dialog is on screen, text is already typed into the agent's own prompt in the terminal (Claude Code's dim placeholder or suggested next prompt, which a reply replaces, does not count), or the screen shows a subagent's conversation, whose prompt messages that subagent. A session agent-manager still marks as waiting after you declined its question takes replies again once its screen is back at the prompt. Prompts and dialogs open the Terminal panel described below. A reply sent while the agent works is queued by Claude Code and shows as queued.

While an agent works, a row above the composer shows how long the turn has run, the tokens it has written and its current step. **Interrupt** stops the turn, as Esc does in the terminal.

## Managing sessions

- **New session:** ＋ in the sidebar header, or the ＋ on a project or group heading to prefill its directory and group. Pick the directory, name (or let the agent name itself), CLI, group, worktree, first prompt, and optionally model and effort.
- **Stop, archive, restore, rename, move, export:** the ⋯ menu in the session header; Revive is a button on a stopped session. Stop asks first, since it ends the agent's process; the session stays listed and Revive resumes the same conversation. To stop only the current turn, use Interrupt while it works.
- **Groups:** "New group" in the sidebar footer; × on a group heading deletes it, moving its sessions to the root.

Rename asks agent-manager (`rename-session`, in 0.50 and newer), which also renames a worktree session's branch. It works from the Mac app and from `agent-desk` run outside an agent-manager terminal; agent-manager refuses it inside one. Delete, restart with a fresh context, and fork stay in agent-manager's TUI (`d`, `R`, `f`) for now. See [docs/upstream/session-commands.md](docs/upstream/session-commands.md).

## Answering prompts

A plugin can also show a decision in a pane beside Claude Code's chat, which leaves the agent at its prompt so you can ask about it first. Agent Desk shows such a decision above the reply box, read from the transcript: the question, its background, the options and the recommendation. Choosing an option fills your reply and Send answers, as in the terminal. It stays until you answer or the agent closes it; closing the pane in the terminal leaves no record, so the card stays then too. This works for any MCP tool named `show_decision` with the fields described in [docs/integration-notes.md](docs/integration-notes.md).

When a session waits on a permission prompt or a question, a Terminal panel opens under its transcript with the agent's screen and a button for each option, plus Cancel (Esc). The Terminal button in the session header opens the panel for any running session; while a question is open it shows or hides the raw screen under it. "Type something" opens a text box: Agent Desk moves the selection onto the option, reads the screen again to confirm the text field is active, then enters your answer through `agent-manager type`. Questions with several parts are answered one at a time, ending with their Submit step. The tab of the question showing is marked, and clicking another goes to it; Previous question and Next question step one at a time. Back on an answered question, the earlier answer is marked Your answer, and choosing another replaces it before Submit; an answer typed into "Type something" reopens in the text box to edit, and the old text is cleared (Ctrl+U) before the new one is entered. In a question that takes several answers, a typed answer is ticked after it is entered, and Include it or Leave it out ticks or unticks it. "Hide screen" keeps only the question and its buttons whenever a waiting session opens the panel; the choice is remembered.

"Color" in the panel shows the screen as the terminal draws it, colors included, through `agent-manager read --styled`. It is read-only: nothing typed there reaches the agent.

**Interactive** (on the desk only) makes the panel a terminal you can type in, for whatever Agent Desk does not handle yet: every key goes to the session as you type it, Esc, Tab, Shift+Tab, Ctrl+C and arrows included, and a paste arrives as one paste. The screen refreshes four times a second while it is on. It is off each time the panel opens; turn it off to go back to the read-only screen. If the agent has exited and the pane is a shell, Agent Desk asks before sending keys there.

Agent Desk answers by pressing keys through agent-manager's tmux server (`tmux -L agentmgr send-keys`), limited to Up, Down, Enter and Escape, plus Left and Right to move between the questions of a prompt with several and Ctrl+U to clear an earlier typed answer, and only while a question is on screen. Before choosing an option it reads the screen again and refuses if the choice changed.

## Search, files and settings

- **Search:** the box at the top of the sidebar (or `/`) searches every Claude session's transcript: prompts, replies, thinking, tool input and tool output. Click a result to see it in context, then open the session.
- **Files:** inline code that names a file, a link to a file, and the Open button on file tools, show the file over the conversation: Markdown formatted (or as source), other text files as numbered, colored lines with the linked line marked. Links between Markdown files open in the viewer, the view follows edits as they land, and Esc or × closes it. On the desk, an HTML page opens in your default browser instead, unless the link names a line; remote devices see its source. Command-click, or the viewer's Open in VS Code, opens the file in VS Code at the right line (`code -g path:line`). Relative paths resolve against the session's directory. If `code` is not on your PATH, run "Shell Command: Install 'code' command in PATH" in VS Code.
- **Settings** (gear in the sidebar): theme (system, light or dark, with a light theme, Paper or Classic, and a dark theme, Ember, Graphite or Slate), font size, reading width, and whether each kind of tool call and thinking starts expanded or collapsed.

## Sessions in containers

One window can show sessions from agent-managers other than the one on this Mac, such as one running in each of your Docker containers. List them in `sources.json` in Agent Desk's config folder (`~/Library/Application Support/agent-desk/` on macOS, `~/.config/agent-desk/` on Linux). The file must be readable only by you (`chmod 600`); Agent Desk refuses it otherwise, and reloads it when it changes.

```json
{
  "pasteDir": "/Users/you/Library/Caches/agent-desk/pastes",
  "sources": [
    {
      "name": "overseer",
      "prefix": ["docker", "exec", "-i", "overseer"],
      "projects": "/Users/you/containers/overseer/claude-home/projects"
    }
  ]
}
```

- `name`: lowercase letters, digits and dashes. A session from this source has the id `<name>.<id>` and shows under `<name> · <folder>`.
- `prefix`: the command every agent-manager and tmux call for this source runs through, as separate arguments. agent-manager must run inside, ideally as `agent-manager serve`.
- `projects`: the folder on this Mac holding the source's Claude Code transcripts (`<project>/<conversation id>.jsonl`), usually the container's mounted `~/.claude/projects`.
- `pasteDir` (optional): where pasted images go. Mount it read-only into each container at the same path so Claude there can open them. Settings shows the folder.

A source that stops answering, such as a stopped container, is marked unavailable with the reason and retried with backoff; the others stay live. Replying, answering prompts, the terminal, stopping, reviving, renaming and starting sessions work for container sessions. The Changes view, file links and grouping by git repository do not, because the container's folders are not on this Mac.

## Remote access

Off by default. Settings → Remote access lets your phone or another computer reach this desk through [Tailscale](https://tailscale.com): turn it on, list the Tailscale logins allowed in, set the host name devices use (your Mac's tailnet name), save, then run the command Settings shows, once, on the Mac. It points Tailscale at Agent Desk's owner-only socket:

```sh
tailscale serve --bg --https=443 "unix:$HOME/Library/Application Support/agent-desk/remote.sock"
```

Open `https://<your-mac>.<tailnet>.ts.net/` on a device signed in to your tailnet. Remote devices never use the local link; Tailscale vouches for who they are.

Or reach it from any browser through a **Cloudflare Tunnel** on a domain you have in Cloudflare. In Cloudflare Zero Trust, add a self-hosted Access application for a name such as `desk.example.com` with a policy for your email. In Settings → Remote access choose Cloudflare Tunnel, enter the team name, the application's audience tag, your email and the host name, and save. Settings then shows the ingress to give a `cloudflared` tunnel, pointing at the same socket and requiring Access. Agent Desk verifies Access's signed token on every request, fetching your team's public signing keys from Cloudflare to do so. Cloudflare can read the traffic; Tailscale cannot. Run `cloudflared` as your own account, since the socket is yours only. Use one proxy at a time: when switching, stop the other one.

Whichever proxy you use, choose what remote devices may do: **Read and answer** (read everything, answer waiting prompts, including typed answers to questions), **Reply** (also send replies and interrupt a working agent) or **Start and stop** (also manage sessions). Remote devices can view files inside a session's folder; settings, rules, catch-up summaries, opening files in the editor, pasting images and browsing folders stay on the desk at every level, and the level can only be changed on the desk.

## Catch-up summaries

Off by default, and refused by the server until you turn it on. Settings → Catch-up summaries adds a "Catch me up" button to sessions: it runs your own Claude Code CLI (`claude -p`) on what happened since you last looked, with no tools, no MCP servers and nothing saved, and shows the summary with the tokens and cost it used. **Each summary spends tokens on your Claude Code provider**, about $0.002 of fixed overhead on the default `haiku` model plus the excerpt. Nothing runs until you press the button; repeating the same request is answered from cache.

## Voice input (Mac app)

The Mac app has a mic button in reply boxes. Press it, speak, and press it again: the words appear in the box for you to check and send; nothing is sent on its own. Speech is turned into text on your Mac by Apple's speech recognizer with on-device recognition required, so no audio leaves it and no service is called. macOS asks for microphone and speech recognition access the first time. If on-device dictation is not installed for your language, add it in System Settings → Keyboard → Dictation. Settings → Voice input hides the button. Browsers and remote devices do not get it; their own keyboard dictation works in any reply box.

## Read aloud

Optional, off unless you set it up. Replies get a 🔊 button that reads them with ElevenLabs. Put your API key in `tts.json` in Agent Desk's config folder (`~/Library/Application Support/agent-desk/` on macOS, `~/.config/agent-desk/` on Linux) and make it readable only by you:

```sh
printf '{"provider": "elevenlabs", "apiKey": "YOUR_KEY", "voiceId": "OPTIONAL_VOICE_ID"}\n' > tts.json
chmod 600 tts.json
```

Agent Desk refuses the file if others can read it, never asks for the key in its UI, and never sends it to the page or logs it. Each press sends that one reply's text, without its code, to ElevenLabs and uses your credits; nothing is read on its own, at most 20 requests a minute go out, and a reply played again comes from memory. Without the file there is no button. Remote devices get it only if you turn on "Remote devices may use read aloud" in Remote access, on the desk. `model` in the file picks the ElevenLabs model (`eleven_multilingual_v2` by default).

## Rules

Settings → Rules: when a session matching a name, project or group reaches a status (waits for you, finishes a turn, hits an error, goes idle), notify you, suggest a reply, or both. A suggested reply appears above the composer with Send, Edit and Dismiss, and is only sent when you press Send. It goes away when the session's status moves on. Rules run while an Agent Desk tab is open.

## Sessions that need you

A session needs you when it is waiting on a question or permission prompt, has errored, or has finished a turn you have not looked at yet. The sidebar's "Needs you" filter and the tab title show the count.

| Key | Action |
| --- | --- |
| ⌘K / Ctrl+K | Switch to any session by name |
| j / k | Next / previous session that needs you |
| / | Search transcripts |
| Esc | Leave the composer or the search box |

"Turn on notifications" in the sidebar enables browser notifications when a session starts waiting or errors, and optionally when a turn finishes. Notifications need an open Agent Desk tab. A session you are looking at does not notify.

## Development

```sh
make dev     # backend on :7319 under air plus Vite on :5173, with hot reload on both
make test    # Go and Vitest
make lint    # gofmt, go vet, staticcheck, ESLint, tsc
make e2e     # Playwright smoke test against fixture sessions
```

`--fixtures <dir>` serves sessions from `<dir>/snapshot.json` and transcripts from `<dir>/claude`, with no agent-manager or tmux. `testdata/fixtures/desk` is the set the smoke test uses.

After a Claude Code upgrade, check the parser against your own transcripts. It prints counts and labels, never content:

```sh
go run ./tools/parsecheck ~/.claude/projects/*/*.jsonl
```

## Security model

- Listens on 127.0.0.1 only.
- A random token is generated at startup and required on every API request and WebSocket. It travels in the URL fragment, which never reaches the server, and the page moves it into session storage.
- Every request must name the server's own host, which blocks DNS rebinding. State-changing requests and WebSocket upgrades must come from the app's own origin.
- No telemetry, and no network calls beyond localhost except two you opt into: Cloudflare's signing keys while remote access through Cloudflare is on, and read aloud once you set up ElevenLabs (below). Agent Desk never calls a model API and never asks for an API key. The optional catch-up summaries, off by default, run your own Claude Code CLI only when you press the button.
- Read-only toward Claude Code's data: nothing is written under `~/.claude`.

Report security problems privately; see [SECURITY.md](SECURITY.md).

## Known limits

Agent Desk reads Claude Code's session transcripts (`~/.claude/projects/**/*.jsonl`). That format is undocumented and changes between releases. Records Agent Desk does not recognize are shown as collapsed raw events rather than dropped, but rendering can lag behind new Claude Code versions.

Session status comes from agent-manager and only advances while agent-manager (its TUI or `agent-manager serve`) is running. It reaches Agent Desk about 2.3 s after a change, because agent-manager stores status on a 2 s cycle. Proposed fixes for this and other gaps are in [docs/upstream](docs/upstream/README.md).

## License

[Apache 2.0](LICENSE). See [NOTICE](NOTICE).
