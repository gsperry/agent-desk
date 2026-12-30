import { useCallback, useEffect, useMemo, useState } from 'react'
import { loadingDoc, type Doc } from '../model/docs'
import type { Pending } from '../model/pending'
import { buildHeader } from '../model/transcript'
import type { SessionView as Session } from '../types'
import type { PathRef } from '../model/paths'
import { OpenPathContext, SessionDirContext, type OpenApp, type PathOpener } from '../session-context'
import { insideDir, opensInBrowser } from '../model/fileview'
import { FileView } from './FileView'
import type { Answer, GroupView, Screen, SessionAction } from '../types'
import { AgentLinksContext } from '../agents-context'
import { agentCounts } from '../model/agents'
import type { CatchUp, Changes, FileText, ModelOptions, ModelResult, SlashCommand, SubAgent } from '../types'
import type { ModelControl } from './ModelDialog'
import { AgentsPanel } from './AgentsPanel'
import { NotesPanel } from './NotesPanel'
import { togglePin } from '../model/pins'
import type { Suggestion } from '../model/rules'
import { costLine } from '../model/summaries'
import { PinsContext, pinsFor, useNotebook } from '../pins-context'
import { ChangesPanel } from './ChangesPanel'
import { blockedReason } from '../model/compose'
import { conflictTitle, type Conflict } from '../model/conflicts'
import { Composer, type Restore } from './Composer'
import { DecisionCard } from './DecisionCard'
import { answersDecision, openDecision, withDecision } from '../model/decision'
import { can, useRemote } from '../remote-context'
import { ContextMeter, ModelBadge } from './ContextMeter'
import { LiveActivity } from './LiveActivity'
import { LivePane } from './LivePane'
import { PendingReplies } from './PendingReplies'
import { SessionActions } from './SessionActions'
import { glyph } from './status'
import { Transcript } from './Transcript'

interface Props {
  session: Session | undefined
  sessionId: string
  doc: Doc | undefined
  pending: Pending[]
  connected: boolean
  insideSession: boolean
  // sourceDown says why the session's source cannot be reached, or null.
  sourceDown?: string | null
  follow: (id: string) => void
  unfollow: (id: string) => void
  loadOlder: (id: string) => void
  send: (id: string, text: string) => void
  dismiss: (id: string, clientId: string) => void
  readScreen: (id: string) => Promise<{ screen?: Screen; message?: string }>
  readStyled: (id: string) => Promise<{ screen?: string; message?: string }>
  answer: (id: string, a: Answer) => Promise<string | null>
  interrupt: (id: string) => Promise<string | null>
  loadOverview: () => Promise<Record<string, { promptAt?: string }> | null>
  openPath: (id: string, ref: PathRef, app: OpenApp) => void
  groups: GroupView[]
  act: (id: string, a: SessionAction) => Promise<string | null>
  modelOptions: (id: string) => Promise<{ data?: ModelOptions; error?: string }>
  setModel: (id: string, model: string, effort: string) => Promise<{ data?: ModelResult; error?: string }>
  // seenMark is how far the reader had looked before opening this session.
  seenMark?: { seq: number }
  // agents is this session's subagents, read by the caller; null until
  // first read.
  agents: SubAgent[] | null
  onOpenAgent: (agentId: string) => void
  readChanges: (id: string, mode: Changes['mode']) => Promise<{ data?: Changes; error?: string }>
  readFile: (id: string, path: string, known?: string) => Promise<{ file?: FileText; error?: string; reason?: string }>
  typeKeys: (id: string, data: string, opts: { paste: boolean; shell: boolean }) => Promise<{ error?: string; reason?: string }>
  conflicts: Conflict[]
  sessions: Session[]
  pasteImage: (image: Blob) => Promise<{ path?: string; error?: string }>
  exportConversation: (conversationId: string) => void
  suggestion?: Suggestion
  dismissSuggestion: (sessionId: string) => void
  loadCommands: (sessionId: string) => Promise<SlashCommand[]>
  // catchUp is set when catch-up summaries are turned on in Settings.
  catchUp?: (sessionId: string, since: number) => Promise<{ data?: CatchUp; error?: string }>
}

// The subagent list refreshes this often while a session is open.

// A session reading waiting has its screen checked this often.
const waitingCheckMs = 1500

// A session at rest has its screen checked this often for a panel.
const panelCheckMs = 2000

// screenKey remembers whether a pane a question opened shows the raw
// screen or only the question and its answers.
const screenKey = 'agent-desk:terminal-screen'

export function SessionView(props: Props) {
  const { session, sessionId, doc, pending, connected, insideSession, follow, unfollow, loadOlder, send, dismiss, readScreen, answer, openPath } = props
  const remoteInfo = useRemote()
  const mayReply = can(remoteInfo, 'reply')
  const local = can(remoteInfo, 'local')
  // viewing is the file shown over the conversation; nonce reopens it
  // fresh when the same link is clicked again.
  // It belongs to one session and is not shown in another.
  const [viewingIn, setViewing] = useState<{ sessionId: string; ref: PathRef; nonce: number } | null>(null)
  const viewing = viewingIn?.sessionId === sessionId ? viewingIn : null
  const dir = session?.directory
  const opener = useMemo<PathOpener>(
    () => ({
      open: (ref, editor) => {
        if (editor && local) openPath(sessionId, ref, 'editor')
        else if (local && opensInBrowser(ref)) openPath(sessionId, ref, 'browser')
        else setViewing({ sessionId, ref, nonce: Date.now() })
      },
      editor: local,
      accepts: local ? () => true : (ref) => insideDir(ref.path, dir),
    }),
    [openPath, sessionId, local, dir],
  )
  const openOutside = useCallback(
    (ref: PathRef, app: OpenApp) => {
      openPath(sessionId, ref, app)
    },
    [openPath, sessionId],
  )
  const { loadOverview } = props
  const promptAt = useCallback(() => loadOverview().then((o) => o?.[sessionId]?.promptAt), [loadOverview, sessionId])
  const [sends, setSends] = useState(0)
  const [showPane, setShowPane] = useState(false)
  // Captured once, so the divider stays put while the session is marked
  // read underneath it.
  const [markAtOpen] = useState(props.seenMark)
  const [agentsOpen, setAgentsOpen] = useState(false)
  const [changesOpen, setChangesOpen] = useState(false)
  const [notesOpen, setNotesOpen] = useState(false)
  const [catchUpState, setCatchUpState] = useState<{ busy: boolean; data?: CatchUp; error?: string } | null>(null)
  const [notebook, setNotebook] = useNotebook(props.session?.agentSessionId)
  const pins = pinsFor(notebook, setNotebook, togglePin)
  const agents = useMemo(() => props.agents ?? [], [props.agents])
  const { onOpenAgent } = props
  const isClaude = session?.tool === 'claude'
  // Changing the model types into the session and drives Claude Code's own
  // picker, so it is offered for a running Claude Code session; the server
  // says when the session is busy.
  const { modelOptions, setModel } = props
  const sessionRunning = session?.running === true
  const modelControl = useMemo<ModelControl | undefined>(
    () =>
      mayReply && isClaude && sessionRunning
        ? {
            options: () => modelOptions(sessionId),
            apply: (model, effort) => setModel(sessionId, model, effort),
          }
        : undefined,
    [mayReply, isClaude, sessionRunning, modelOptions, setModel, sessionId],
  )
  const agentLinks = useMemo(() => {
    const byToolUse = new Map(agents.map((a) => [a.toolUseId, a.id]))
    const ids = new Set(agents.map((a) => a.id))
    return {
      agentFor: (toolUseId: string) => byToolUse.get(toolUseId),
      has: (id: string) => ids.has(id),
      open: onOpenAgent,
    }
  }, [agents, onOpenAgent])
  const counts = agentCounts(agents)
  const [restore, setRestore] = useState<Restore | undefined>()
  useEffect(() => {
    follow(sessionId)
    return () => {
      unfollow(sessionId)
    }
  }, [sessionId, follow, unfollow])

  const d = doc ?? loadingDoc
  const header = useMemo(() => buildHeader(d.items), [d.items])
  const decision = useMemo(() => openDecision(d.items), [d.items])
  // An answer on its way hides the decision before the transcript has it;
  // one that failed brings it back.
  const deciding = pending.some((p) => p.state !== 'failed' && answersDecision(p.text))

  // A session reading waiting is asked about its screen: agent-manager sets
  // waiting when a question or permission prompt opens and leaves it there
  // when the user declines one, so the agent can be back at its prompt.
  // Until the screen is read, a question is assumed.
  // The server checks the screen again before any text is typed.
  const waiting = session?.running === true && session.status === 'waiting'
  // panel is set when the screen shows a panel instead, such as /mcp opened
  // after a declined prompt left the status at waiting.
  const [checked, setChecked] = useState<{ sessionId: string; asking: boolean; panel: boolean } | null>(null)
  const asking = waiting && checked?.sessionId === sessionId ? checked.asking : undefined
  useEffect(() => {
    if (!waiting) return
    let live = true
    const check = () => {
      void readScreen(sessionId).then((r) => {
        if (live && r.screen) setChecked({ sessionId, asking: (r.screen.dialog?.options.length ?? 0) > 0, panel: r.screen.panel !== undefined })
      })
    }
    check()
    const t = setInterval(check, waitingCheckMs)
    return () => {
      live = false
      clearInterval(t)
    }
  }, [waiting, readScreen, sessionId])
  const questionUp = waiting && asking !== false
  // A slash command such as /mcp opens a panel while agent-manager reports
  // the session idle, so a session at rest has its screen read too, less
  // often, and a panel opens the pane on its own.
  const atRest = session?.running === true && (session.status === 'idle' || session.status === 'finished' || session.status === 'interrupted')
  const [panelSeen, setPanelSeen] = useState<{ sessionId: string; up: boolean } | null>(null)
  useEffect(() => {
    if (!atRest) return
    let live = true
    const check = () => {
      void readScreen(sessionId).then((r) => {
        if (live) setPanelSeen({ sessionId, up: r.screen?.panel !== undefined })
      })
    }
    check()
    const t = setInterval(check, panelCheckMs)
    return () => {
      live = false
      clearInterval(t)
    }
  }, [atRest, readScreen, sessionId])
  const panelUp =
    (atRest && panelSeen?.sessionId === sessionId && panelSeen.up) || (waiting && checked?.sessionId === sessionId && checked.panel)
  // The pane opens on its own for a question, or when a reply was refused
  // because a dialog is on screen that the status did not show.
  const dialogRefusal = pending.some((p) => p.state === 'failed' && p.reason === 'dialog')
  const forced = questionUp || dialogRefusal || panelUp
  const paneOpen = session?.running === true && (showPane || forced)
  // In a pane a question opened, the raw screen is hidden unless chosen.
  const [screenOn, setScreenOnState] = useState(() => localStorage.getItem(screenKey) === 'on')
  const setScreenOn = useCallback((on: boolean) => {
    localStorage.setItem(screenKey, on ? 'on' : 'off')
    setScreenOnState(on)
  }, [])

  if (!session) {
    return (
      <main className="main">
        <div className="empty">This session no longer exists in agent-manager.</div>
      </main>
    )
  }

  return (
    <OpenPathContext.Provider value={session.source ? null : opener /* a container's files are not on this Mac */}>
    <SessionDirContext.Provider value={session.directory}>
    <AgentLinksContext.Provider value={agentLinks}>
    <PinsContext.Provider value={session.agentSessionId ? pins : null}>
        <main className="main">
          <header className="session-head">
            <div className="session-title">
              <span className={`glyph status-${session.status}`} aria-hidden>
                {glyph(session.status)}
              </span>
              <h1>{session.name}</h1>
              {session.source && (
                <span className="chip source-chip" title={`Runs in ${session.source}, reached through its prefix in sources.json`}>
                  {session.source}
                </span>
              )}
              <span className={`chip status-chip status-${session.status}`}>
                {session.status}
                {counts.running > 0 && session.status !== 'working' ? ` · ${String(counts.running)} agent${counts.running === 1 ? '' : 's'} running` : ''}
              </span>
              <span className="session-info">
                {header.permissionMode && <span>{header.permissionMode}</span>}
                <ModelBadge items={d.items} />
                <ContextMeter items={d.items} />
              </span>
            {props.conflicts.length > 0 && (
            <span className="chip conflict-chip" title={conflictTitle(props.conflicts, props.sessions)}>
              ⚠ {props.conflicts.length} shared file{props.conflicts.length === 1 ? '' : 's'}
            </span>
          )}
          <div className="session-views" role="group" aria-label="Views">
          {!session.source && (
          <button
            type="button"
            className="chip chip-button changes-toggle"
            aria-pressed={changesOpen}
            onClick={() => {
              setChangesOpen(!changesOpen)
              setAgentsOpen(false)
              setNotesOpen(false)
            }}
          >
            Changes
          </button>
          )}
          {counts.total > 0 && (
              <button
                type="button"
                className="chip chip-button agents-toggle"
                aria-pressed={agentsOpen}
                onClick={() => {
                  setAgentsOpen(!agentsOpen)
                  setNotesOpen(false)
                }}
              >
                Agents {counts.running > 0 ? `${String(counts.running)} running · ` : ''}
                {counts.total}
              </button>
            )}
              {props.catchUp && can(remoteInfo, 'local') && isClaude && session.agentSessionId && (
                <button
                  type="button"
                  className="chip chip-button catchup-toggle"
                  disabled={catchUpState?.busy}
                  title="Summarize what happened since you last looked. Costs tokens on your Claude Code provider."
                  onClick={() => {
                    const run = props.catchUp
                    if (!run) return
                    setCatchUpState({ busy: true })
                    // Since the last look when something is new, else the most
                    // recent part of the transcript.
                    const latest = d.items.at(-1)?.seq
                    const since = markAtOpen && latest !== undefined && markAtOpen.seq < latest ? markAtOpen.seq : -1
                    void run(sessionId, since).then((r) => {
                      setCatchUpState({ busy: false, ...r })
                    })
                  }}
                >
                  {catchUpState?.busy ? 'Summarizing…' : 'Catch me up'}
                </button>
              )}
              {session.agentSessionId && (
                <button
                  type="button"
                  className="chip chip-button notes-toggle"
                  aria-pressed={notesOpen}
                  onClick={() => {
                    setNotesOpen(!notesOpen)
                    setAgentsOpen(false)
                    setChangesOpen(false)
                  }}
                >
                  Notes{notebook.pins.length > 0 ? ` · ${String(notebook.pins.length)}` : ''}
                </button>
              )}
              {session.running && (
                <button
                  type="button"
                  className="chip chip-button terminal-toggle"
                  aria-pressed={forced && !showPane ? screenOn : paneOpen}
                  title={forced && !showPane ? 'Show or hide the raw screen under the question' : undefined}
                  onClick={() => {
                    // A question keeps the pane open; the button then shows
                    // or hides the raw screen.
                    if (forced && !showPane) setScreenOn(!screenOn)
                    else setShowPane(!showPane)
                  }}
                >
                  Terminal
                </button>
              )}
              </div>
              <SessionActions
                session={session}
                groups={props.groups}
                act={props.act}
                manage={can(remoteInfo, 'manage')}
                model={modelControl}
                onExport={
                  isClaude && session.agentSessionId && d.items.length > 0
                    ? () => {
                        if (session.agentSessionId) props.exportConversation(session.agentSessionId)
                      }
                    : undefined
                }
              />
            </div>
            <div className="session-sub">
              {header.title && <span>{header.title}</span>}
              <span className="muted" title={d.path ?? session.directory}>
                {session.project.name}
                {session.branch ? ` · ${session.branch}` : ''}
              </span>
            {header.prLinks.map((pr) => (
                <a key={pr.url} href={pr.url} target="_blank" rel="noreferrer noopener" className="pr-link">
                  PR {pr.number !== undefined ? `#${String(pr.number)}` : ''}
                </a>
              ))}
            </div>
          </header>
          <StatusBanner session={session} doc={d} />
          {catchUpState && !catchUpState.busy && (
            <section className="catchup" aria-label="Catch-up summary">
              {catchUpState.data ? (
                <div>
                  <p className="catchup-text">{catchUpState.data.text}</p>
                  <p className="muted catchup-cost">{costLine(catchUpState.data)}</p>
                </div>
              ) : (
                <p className="catchup-error">{catchUpState.error ?? 'The summary failed.'}</p>
              )}
              <button
                type="button"
                className="link-button"
                onClick={() => {
                  setCatchUpState(null)
                }}
              >
                Close
              </button>
            </section>
          )}
          <div className="transcript-host">
          {d.items.length > 0 || pending.length > 0 ? (
            <Transcript
              sessionId={sessionId}
              items={d.items}
              hasMore={d.hasMore}
              loadingOlder={d.loadingOlder}
              live={session.running}
              followKey={sends}
            markAtOpen={markAtOpen}
          filterable
              onLoadOlder={() => {
                loadOlder(sessionId)
              }}
              trailing={
                <PendingReplies
                  pending={pending}
                  onRetry={(p) => {
                    dismiss(sessionId, p.clientId)
                    send(sessionId, p.text)
                  }}
                  onEdit={(p) => {
                    dismiss(sessionId, p.clientId)
                    setRestore({ text: p.text, nonce: Date.now() })
                  }}
                  onDismiss={(p) => {
                    dismiss(sessionId, p.clientId)
                  }}
                />
              }
            />
          ) : (
            <div className="empty">{emptyText(session, d)}</div>
          )}
          {viewing && (
            <FileView
              key={viewing.nonce}
              sessionId={sessionId}
              target={viewing.ref}
              dir={session.directory}
              read={props.readFile}
              openOutside={local ? openOutside : undefined}
              accepts={opener.accepts}
              onClose={() => {
                setViewing(null)
              }}
            />
          )}
          </div>
          {paneOpen && (
            <LivePane
              sessionId={sessionId}
              read={readScreen}
              readStyled={props.readStyled}
              answer={answer}
              screenOn={screenOn}
              onScreenOn={setScreenOn}
              typeKeys={can(remoteInfo, 'local') ? props.typeKeys : undefined}
              onClose={
                showPane
                  ? () => {
                      setShowPane(false)
                    }
                  : undefined
              }
            />
          )}
          {decision && !deciding && session.running && (
            <DecisionCard
              key={decision.id}
              decision={decision}
              onChoose={
                mayReply
                  ? (i) => {
                      setRestore({ text: '', nonce: Date.now(), merge: (draft) => withDecision(draft, decision, i) })
                    }
                  : undefined
              }
            />
          )}
          {props.suggestion && mayReply && (
            <div className="suggestion" role="status" aria-label="Suggested reply">
              <div className="suggestion-text">
                <span className="muted">Rule “{props.suggestion.ruleName}” suggests replying:</span>
                <p>{props.suggestion.text}</p>
              </div>
              <div className="suggestion-actions">
                <button
                  type="button"
                  className="send"
                  disabled={blockedReason(session, connected, insideSession, asking, props.sourceDown) !== null}
                  title={blockedReason(session, connected, insideSession, asking, props.sourceDown) ?? undefined}
                  onClick={() => {
                    if (!props.suggestion) return
                    send(sessionId, props.suggestion.text)
                    setSends((n) => n + 1)
                    props.dismissSuggestion(sessionId)
                  }}
                >
                  Send
                </button>
                <button
                  type="button"
                  className="secondary"
                  onClick={() => {
                    if (!props.suggestion) return
                    setRestore({ text: props.suggestion.text, nonce: Date.now() })
                    props.dismissSuggestion(sessionId)
                  }}
                >
                  Edit
                </button>
                <button
                  type="button"
                  className="link-button"
                  onClick={() => {
                    props.dismissSuggestion(sessionId)
                  }}
                >
                  Dismiss
                </button>
              </div>
            </div>
          )}
          {session.running && session.status === 'working' && (
            <LiveActivity
              items={d.items}
              dir={session.directory}
              promptAt={promptAt}
              onInterrupt={
                mayReply
                  ? () => props.interrupt(sessionId)
                  : undefined
              }
            />
          )}
          {mayReply ? (
            <Composer
              key={sessionId}
              session={session}
              connected={connected}
              insideSession={insideSession}
              sourceDown={props.sourceDown}
              asking={asking}
              restore={restore}
              pasteImage={can(remoteInfo, 'local') ? props.pasteImage : undefined}
              loadCommands={props.loadCommands}
              onSend={(text) => {
                send(sessionId, text)
                setSends((n) => n + 1)
              }}
            />
          ) : (
            <p className="muted remote-no-reply">Replies are off for remote devices at this level. Waiting prompts can still be answered in the Terminal panel.</p>
          )}
          {changesOpen && (
          <ChangesPanel
            sessionId={sessionId}
            canSend={mayReply ? blockedReason(session, connected, insideSession, asking, props.sourceDown) : 'Replies are off for remote devices at this level.'}
            load={props.readChanges}
            onSend={(text) => {
              send(sessionId, text)
              setSends((n) => n + 1)
              setChangesOpen(false)
            }}
            onClose={() => {
              setChangesOpen(false)
            }}
          />
        )}
        {agentsOpen && (
            <AgentsPanel
              agents={agents}
              onOpen={onOpenAgent}
              onClose={() => {
                setAgentsOpen(false)
              }}
            />
          )}
        {notesOpen && (
          <NotesPanel
            notebook={notebook}
            onChange={setNotebook}
            onClose={() => {
              setNotesOpen(false)
            }}
          />
        )}
        </main>
    </PinsContext.Provider>
    </AgentLinksContext.Provider>
    </SessionDirContext.Provider>
    </OpenPathContext.Provider>
  )
}

function StatusBanner({ session, doc }: { session: Session; doc: Doc }) {
  if (!session.running) {
    return <div className="banner info">This session is not running. Revive it in agent-manager with v to continue it.</div>
  }
  if (doc.status === 'gone') {
    return <div className="banner warn">The transcript file was deleted. Showing what was loaded before.</div>
  }
  return null
}

function emptyText(session: Session, doc: Doc): string {
  switch (doc.status) {
    case 'loading':
      return 'Loading transcript…'
    case 'pending':
      return 'Waiting for the first turn. Claude Code writes the transcript after its first reply.'
    case 'unsupported':
      return `Transcripts are available for Claude Code sessions. This session runs ${session.tool}.`
    case 'unknown_session':
      return 'This session no longer exists in agent-manager.'
    case 'gone':
      return 'The transcript file was deleted.'
    case 'ok':
      return 'The transcript has no messages yet.'
  }
}
