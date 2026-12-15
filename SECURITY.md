# Security

## Reporting a problem

Report vulnerabilities privately through GitHub: the repository's **Security** tab, then **Report a vulnerability**. Please do not open a public issue for a security problem.

Include what you found, how to reproduce it, and what an attacker gains. You can expect an acknowledgement within a week.

## Supported versions

Only the latest `main` is supported. There are no maintained release branches.

## Security model

Agent Desk can type into agent sessions and start new ones, so access to its API is equivalent to instructing an AI agent with your account's permissions. It defends that API as follows:

- It listens on 127.0.0.1 only.
- Each start generates a random 32-byte token. The browser receives it in the URL fragment, which never reaches the server or logs, and keeps it in session storage. Every API request and WebSocket must present it.
- Every request must name the server's own host, which blocks DNS rebinding.
- State-changing requests and WebSocket upgrades must come from the app's own origin.
- Responses carry a Content Security Policy, `X-Frame-Options: DENY`, and `nosniff`.
- Child processes (`agent-manager`, `tmux`, `code`, `git`) run with argument lists, never a shell, and with timeouts. Values that could look like flags are passed as `--flag=value` or after `--`.
- Transcript content is rendered without raw HTML.

- The browser opens through an owner-only launcher file, so the token never appears in a process's arguments, which other accounts can read.

Remote access, off by default:

- Remote devices reach a second listener: a Unix socket in an owner-only directory (`remote.sock` beside the settings file), which `tailscale serve`, running as root, forwards to and which no other account on the machine can connect to. Tailscale removes any client-supplied identity headers and sets `Tailscale-User-Login`; only logins listed in the settings get in. For a socket target it sends `Host: localhost` and the tailnet name in `X-Forwarded-Host`, which it always overwrites; Agent Desk trusts that header only on the socket, only with that Host, and only while Tailscale is the configured proxy. The local token is never accepted there, and the identity header is never accepted on the local listener.
- Through Cloudflare instead (one proxy at a time; the other's identity is ignored): `cloudflared` forwards a tunnel to the same socket, behind a Cloudflare Access application. Agent Desk verifies the `Cf-Access-Jwt-Assertion` token on every request itself (RS256 only, the team's issuer, the application's audience tag, expiry and not-before within a minute's leeway), then checks the email against the allowed list. Plain identity headers such as `Cf-Access-Authenticated-User-Email` count for nothing, so a tunnel without Access gets no one in. Under Tailscale, requests carrying Cloudflare's edge headers (`Cf-Ray`, `Cf-Connecting-Ip`, the Access token) are refused, in case a tunnel is left running. `cloudflared` must run as your account (or root) to reach the socket. The public signing keys come from `https://<team>.cloudflareaccess.com`, one of the two opt-in network calls Agent Desk makes (the other is read aloud, below): only when a token names a key not yet held or the held keys are a day old, at most once a minute and one fetch at a time, without following redirects, keys under 2048 bits ignored. Cloudflare ends TLS at its edge and can read the traffic.
- Every remote request must name the configured host; state-changing requests and WebSocket upgrades must come from that host's HTTPS origin. A request the browser marks as sent from another site (`Sec-Fetch-Site: cross-site` or `same-site`) is refused, apart from following a link to a page, since the proxy vouches for the device and not for the page that sent the request.
- Sources: `sources.json` names commands Agent Desk runs (each source's prefix), so it must be owned by you and readable only by you, and it changes only in the file; Settings shows it read-only and `/api/sources` is desk-only. Calls run as `prefix… agent-manager <args>` or `prefix… tmux -L agentmgr <args>`, an argument list, never a shell; session ids, prompts and keys are separate arguments. A remote device acts on container sessions at the same levels as local ones.
- Each route declares the level it needs (read and answer, reply, start and stop), pinned by a test. Read and answer includes typing an answer into a question's "Type something" field; its keys (Up, Down, Enter, Escape, Left and Right between the questions of a prompt with several, and Ctrl+U to clear an earlier typed answer) are pressed only while a question is on screen. Read aloud, which spends the owner's ElevenLabs credits, needs the reply level and the owner's "Remote devices may use read aloud" switch, which only the desk can change. Pressing keys in a panel a slash command opened (/mcp, /config and the like), which can change settings, needs the reply level; only the keys the panel's footer offers are pressed (arrows, Enter, Escape, Space, Tab), on the panel the user saw. Interrupt, which presses Escape in a working session, needs the reply level, as does changing a Claude Code session's model and effort, which types `/model` into an idle session, moves through Claude Code's picker with the arrow keys and presses `s` to apply the choice to that session only (never Enter, which would save it as the user's default), as do messaging a subagent, which presses Down, Up and Enter in Claude Code's agent list and types through `agent-manager type`, and stopping one, which presses `x` there only while the list offers "x to stop". Renaming a session, which also renames a worktree session's branch, needs the start and stop level. Viewing a text file a transcript names needs the read and answer level and is limited to files inside the session's folder, checked on the server with symlinks resolved; files over 1 MB and binary files are refused. Settings, rules, catch-up summaries, opening files in the editor, pasting images, listing folders on disk and typing in the interactive terminal are refused remotely at every level.
- The interactive terminal sends keys only while the user has switched a session's terminal to Interactive on the desk: each batch (4 KB at most; a paste 64 KB) goes to the pane through `tmux -L agentmgr send-keys -H` or a bracketed `paste-buffer -p`, as arguments, under the session's lock, and nothing about it is logged. When the pane has dropped to a shell because the agent exited, keys are refused until the user confirms, since they would run as shell commands.
- Turning remote access off, removing a login, switching proxy, or changing the Access team or audience tag closes that device's open connections at once. A connection opened through Cloudflare closes when its Access token expires, and the page reconnects with a fresh one.
- The settings live in an owner-only file and change only through the local listener.
- A process running as your own account (or root) can still connect to the socket and claim an identity; it could already drive agent-manager directly, so that stays out of scope, as below.

Known limits:

- The URL with the token is printed when Agent Desk starts. Do not redirect that output to a file other accounts can read.
- A reply or first prompt is passed to agent-manager as a command argument, so another account on the same machine running `ps` at that moment could read the text. Proposed upstream: [type --at-rest](docs/upstream/type-at-rest.md) asks agent-manager to accept text on stdin.

Out of scope: an attacker who already runs code as your user account. That account can drive agent-manager directly.

## Voice input

Only in the Mac app on the desk. The page can start and stop the bundled `agent-desk-dictate` helper and nothing else; the helper runs only between two presses of the mic button (or until 30 seconds without speech, the window closes, the page reloads, or five minutes pass), uses Apple's speech recognizer with on-device recognition required, so audio is never sent to Apple or anyone else, keeps no audio, and passes back only the text heard. macOS asks for microphone and speech recognition access the first time, under the app's name.

## Read aloud

Off unless `tts.json` in Agent Desk's config folder holds an ElevenLabs key the owner put there; the file is refused unless only its owner can read it. The key is read by the server only, sent only in the request to `https://api.elevenlabs.io`, and never returned to the page, a remote device or the log. Each request carries one reply's text without its code (fenced, indented and `<pre>` blocks are left out, and an inline code span is read only when it is one plain word of letters, so paths, commands and keys stay on the desk), is made only when someone presses that reply's Read aloud button, follows no redirects, and is limited to 20 a minute.
