import type { OpenApp } from './session-context'
import { sourceDown, spawnSources } from './model/sources'
import { useCallback, useEffect, useMemo, useState, useRef } from 'react'
import { takeToken } from './auth'
import { SessionView } from './components/SessionView'
import { Sidebar, type ViewOptions } from './components/Sidebar'
import { ConfirmDialog } from './components/Dialog'
import { NewGroup } from './components/NewGroup'
import { NewSession } from './components/NewSession'
import { ConversationView, HistoryList } from './components/History'
import { Overview } from './components/Overview'
import { SearchView } from './components/SearchView'
import { Settings } from './components/Settings'
import { UsageView } from './components/UsageView'
import { Welcome } from './components/Welcome'
import { SubagentPage } from './components/SubagentPage'
import { agentFromPath, agentPath } from './model/agents'
import { NotifyControls } from './components/Sidebar'
import { StartAtLogin } from './components/StartAtLogin'
import { markWelcomed, welcomed } from './model/welcome'
import { Switcher } from './components/Switcher'
import { attentionCount, nextAttention, ordered } from './model/attention'
import { groupSessions } from './model/sidebar'
import type { Conflicts } from './model/conflicts'
import { conversationTitle, sessionsByConversation } from './model/history'
import type { PathRef } from './model/paths'
import { loadSnippets, saveSnippets, type Snippet } from './model/snippets'
import { loadTemplates, saveTemplates, upsertTemplate, type Template } from './model/templates'
import { defaultSummaries, takeLegacySummaries, type SummarySettings } from './model/summaries'
import { directorySuggestions, resumeDefaults, spawnDefaults } from './model/spawn'
import { resolveTheme } from './model/themes'
import { loadViewPrefs, saveViewPrefs, widths, type ViewPrefs } from './model/viewprefs'
import { Store, useStore } from './store'
import type { Answer, Conversation, Project, SessionAction, SpawnRequest, SpeechStatus, SubAgent } from './types'
import { SnippetsContext } from './snippets-context'
import { RemoteContext, can, localInfo, useRemote, type RemoteInfo, type RemoteLevel } from './remote-context'
import type { RemoteSettings } from './components/RemoteAccess'
import { ViewPrefsContext } from './viewprefs-context'
import { desktopInvoke, setBadge } from './notify'
import { SpeakContext, player } from './speech'
import { DictateContext, desktopDictate } from './dictate'

const token = takeToken()

export default function App() {
  // With no token, this may be a remote device behind a proxy that proves
  // who it is; the server says so through whoami.
  const [boot, setBoot] = useState<{ token: string; remote: RemoteInfo } | 'none' | null>(token ? { token, remote: localInfo } : null)
  useEffect(() => {
    if (token) return
    void fetch('/api/whoami')
      .then((r) => (r.ok ? (r.json() as Promise<{ remote?: boolean; level?: RemoteLevel; user?: string }>) : null))
      .then((w) => {
        setBoot(w?.remote && w.level ? { token: '', remote: { remote: true, level: w.level, user: w.user } } : 'none')
      })
      .catch(() => {
        setBoot('none')
      })
  }, [])
  if (boot === null) return null
  if (boot === 'none') return <NoToken />
  return (
    <RemoteContext.Provider value={boot.remote}>
      <Desk token={boot.token} />
    </RemoteContext.Provider>
  )
}

function sessionFromPath(): string | null {
  const m = /^\/s\/([^/]+)/.exec(window.location.pathname)
  return m?.[1] ? decodeURIComponent(m[1]) : null
}

// historyFromPath reads /history (the list) and /history/<id> (one
// conversation); null means the page is not in history.
function historyFromPath(): { id: string | null } | null {
  const p = window.location.pathname
  if (p === '/history' || p === '/history/') return { id: null }
  const m = /^\/history\/([^/]+)/.exec(p)
  return m?.[1] ? { id: decodeURIComponent(m[1]) } : null
}

function usageFromPath(): boolean {
  return window.location.pathname === '/usage'
}

function welcomeFromPath(): boolean {
  return window.location.pathname === '/welcome'
}

// firstRun opens the welcome screen on the desk once, the first time Agent
// Desk opens on the overview. Settings opens it after that.
function firstRun(remote: boolean): boolean {
  if (remote || window.location.pathname !== '/' || welcomed(localStorage)) return false
  markWelcomed(localStorage)
  history.replaceState(null, '', '/welcome')
  return true
}

const noPending: never[] = []

// The open session's subagents are read again this often.
const agentsRefreshMs = 3000

function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
}

function Desk({ token }: { token: string }) {
  const remoteInfo = useRemote()
  const store = useMemo(() => new Store(token), [token])
  useEffect(() => store.start(), [store])
  const { conn, data, pending, acks, prefs, permission, toast, seen, rules, suggestions } = useStore(store)
  const [selected, setSelected] = useState<string | null>(sessionFromPath)
  // agentRoute is the subagent open at /s/<session>/agents/<id>.
  const [agentRoute, setAgentRoute] = useState<string | null>(() => agentFromPath(window.location.pathname))
  const [historyRoute, setHistoryRoute] = useState<{ id: string | null } | null>(historyFromPath)
  const [conversations, setConversations] = useState<Conversation[] | null>(null)
  const [usageOpen, setUsageOpen] = useState(usageFromPath)
  // autoWelcome is the checklist opening by itself on the first run, which
  // the demo skips.
  const [autoWelcome, setAutoWelcome] = useState(() => !remoteInfo.remote && !welcomeFromPath() && firstRun(remoteInfo.remote))
  const [welcomeOpen, setWelcomeOpen] = useState(() => autoWelcome || (!remoteInfo.remote && welcomeFromPath()))
  const [view, setView] = useState<ViewOptions>({ showArchived: false, onlyAttention: false })
  const [switcher, setSwitcher] = useState(false)
  const [visible, setVisible] = useState(document.visibilityState === 'visible')
  const [viewPrefs, setViewPrefs] = useState<ViewPrefs>(() => loadViewPrefs(localStorage))
  // The prefs as loaded are not saved back, so defaults keep reaching
  // fields the reader never changed.
  const loadedPrefs = useRef(viewPrefs)
  const [settingsOpen, setSettingsOpen] = useState(false)
  // Read aloud's status, read again whenever Settings closes, since
  // tts.json may have just been set up.
  const [speech, setSpeech] = useState<SpeechStatus | null>(null)
  useEffect(() => {
    if (settingsOpen) return
    let live = true
    void store.speechStatus().then((st) => {
      if (live) setSpeech(st)
    })
    return () => {
      live = false
    }
  }, [store, settingsOpen])
  // Voice input exists only in the Mac app, on the desk.
  const bridge = useMemo(() => (remoteInfo.remote ? null : desktopDictate()), [remoteInfo.remote])
  const dictate = viewPrefs.dictation ? bridge : null
  const speakFetch = useMemo(() => (speech?.available ? (text: string) => store.speak(text) : null), [speech, store])
  useEffect(() => () => {
    player.stop()
  }, [])
  const [snippets, setSnippets] = useState<Snippet[]>(() => loadSnippets(localStorage))
  useEffect(() => {
    saveSnippets(localStorage, snippets)
  }, [snippets])
  // The server keeps the summary settings and refuses summaries while they
  // are off. Settings this browser kept before are carried over once.
  const [summaries, setSummariesState] = useState<SummarySettings>(defaultSummaries)
  useEffect(() => {
    if (remoteInfo.remote) return
    let live = true
    void store.summarySettings().then(async (saved) => {
      const legacy = takeLegacySummaries(localStorage)
      let current = saved ?? defaultSummaries
      if (legacy?.enabled && !current.enabled) {
        current = legacy
        await store.saveSummarySettings(legacy)
      }
      if (live) setSummariesState(current)
    })
    return () => {
      live = false
    }
  }, [store, remoteInfo.remote])
  const setSummaries = useCallback(
    (s: SummarySettings) => {
      setSummariesState(s)
      void store.saveSummarySettings(s).then((error) => {
        if (error) store.showToast(`Summary settings were not saved: ${error}`)
      })
    },
    [store],
  )
  const [templates, setTemplates] = useState<Template[]>(() => loadTemplates(localStorage))
  useEffect(() => {
    saveTemplates(localStorage, templates)
  }, [templates])
  // searchText is the sidebar box; searchQuery is the search being shown,
  // set once the text settles.
  const [searchText, setSearchText] = useState('')
  const [searchQuery, setSearchQuery] = useState<string | null>(null)
  const [searchArchived, setSearchArchived] = useState(false)
  type Modal = { kind: 'spawn'; initial: SpawnRequest; resumeTitle?: string } | { kind: 'group' } | { kind: 'deleteGroup'; path: string; busy: boolean; error: string | null }
  const [modal, setModal] = useState<Modal | null>(null)
  const [conflicts, setConflicts] = useState<Conflicts>({})

  // Shared-file warnings refresh on their own cadence; they depend on
  // transcripts, not session status.
  useEffect(() => {
    let live = true
    const load = () => {
      void store.conflicts().then((c) => {
        if (live && c) setConflicts(c)
      })
    }
    load()
    const t = setInterval(load, 10_000)
    return () => {
      live = false
      clearInterval(t)
    }
  }, [store])

  useEffect(() => {
    const q = searchText.trim()
    const t = setTimeout(() => {
      setSearchQuery(q.length >= 2 ? q : null)
    }, 300)
    return () => {
      clearTimeout(t)
    }
  }, [searchText])

  useEffect(() => {
    if (viewPrefs !== loadedPrefs.current) saveViewPrefs(localStorage, viewPrefs)
    const root = document.documentElement
    root.style.setProperty('--font-size', `${String(viewPrefs.fontSize)}px`)
    root.style.setProperty('--reading-width', widths[viewPrefs.width])
  }, [viewPrefs])

  // The theme follows the reader's choice, and the system's light or dark
  // setting while the mode is System.
  useEffect(() => {
    const query = window.matchMedia('(prefers-color-scheme: dark)')
    const apply = () => {
      const { id, mode } = resolveTheme(viewPrefs, query.matches)
      document.documentElement.dataset.theme = id
      document.documentElement.dataset.mode = mode
    }
    apply()
    query.addEventListener('change', apply)
    return () => {
      query.removeEventListener('change', apply)
    }
  }, [viewPrefs])

  const sessions = useMemo(() => data.sessions?.sessions ?? [], [data.sessions])
  const amGroups = useMemo(() => data.sessions?.groups ?? [], [data.sessions])
  const groups = useMemo(() => groupSessions(sessions, { ...view, acks, groups: amGroups, order: viewPrefs.order }), [sessions, view, acks, amGroups, viewPrefs.order])
  // Folder suggestions per source ('' is this Mac): a container's folders
  // mean nothing on the Mac, and the other way round.
  const directories = useMemo(() => {
    const out: Record<string, string[]> = { '': directorySuggestions(sessions.filter((s) => !s.source), amGroups) }
    for (const src of data.sessions?.sources ?? []) {
      out[src.name] = directorySuggestions(
        sessions.filter((s) => s.source === src.name),
        src.groups ?? [],
      )
    }
    return out
  }, [sessions, amGroups, data.sessions?.sources])
  // j/k walk every session that needs the human, even when filters hide some.
  const walkOrder = useMemo(() => ordered(groupSessions(sessions, { showArchived: false, acks, groups: amGroups, order: viewPrefs.order })), [sessions, acks, amGroups, viewPrefs.order])
  const attention = attentionCount(sessions, acks)

  const select = useCallback((id: string) => {
    history.pushState(null, '', `/s/${encodeURIComponent(id)}`)
    setSelected(id)
    setAgentRoute(null)
    setHistoryRoute(null)
    setUsageOpen(false)
    setWelcomeOpen(false)
    setSearchText('')
    setSearchQuery(null)
  }, [])

  useEffect(() => {
    const onPop = () => {
      setSelected(sessionFromPath())
      setAgentRoute(agentFromPath(window.location.pathname))
      setHistoryRoute(historyFromPath())
      setUsageOpen(usageFromPath())
      setWelcomeOpen(!remoteInfo.remote && welcomeFromPath())
    }
    const onVisibility = () => {
      setVisible(document.visibilityState === 'visible')
    }
    window.addEventListener('popstate', onPop)
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      window.removeEventListener('popstate', onPop)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [remoteInfo.remote])

  useEffect(() => {
    store.setOnOpen(select)
    store.setViewing(selected, visible)
  }, [store, select, selected, visible])

  // The open session counts as read while the page is visible.
  const selectedSession = sessions.find((s) => s.id === selected)
  const lastSeq = selected ? data.docs[selected]?.items.at(-1)?.seq : undefined
  useEffect(() => {
    const conv = selectedSession?.agentSessionId
    const at = selectedSession?.lastActivity
    if (!visible || !conv || !at || lastSeq === undefined) return
    store.markViewed(conv, at, lastSeq)
  }, [store, visible, selectedSession?.agentSessionId, selectedSession?.lastActivity, lastSeq])

  useEffect(() => {
    document.title = attention > 0 ? `(${String(attention)}) Agent Desk` : 'Agent Desk'
    setBadge(attention)
  }, [attention])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // Shortcuts act on the page, so none runs behind an open dialog; the
      // switcher's own Cmd+K closes it.
      const dialog = document.querySelector('[role="dialog"]') !== null
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        if (dialog && !switcher) return
        e.preventDefault()
        setSwitcher((open) => !open)
        return
      }
      if (dialog || isTyping(e.target) || e.metaKey || e.ctrlKey || e.altKey) return
      if (e.key === '/') {
        e.preventDefault()
        document.getElementById('search-box')?.focus()
        return
      }
      if (e.key === 'j' || e.key === 'k') {
        const id = nextAttention(walkOrder, acks, selected, e.key === 'j' ? 1 : -1)
        if (id) {
          e.preventDefault()
          select(id)
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('keydown', onKey)
    }
  }, [switcher, walkOrder, acks, selected, select])

  const follow = useCallback((id: string) => {
    store.follow(id)
  }, [store])
  const unfollow = useCallback((id: string) => {
    store.unfollow(id)
  }, [store])
  const loadOlder = useCallback((id: string) => {
    void store.loadOlder(id)
  }, [store])
  const send = useCallback((id: string, text: string) => {
    void store.send(id, text)
  }, [store])
  const dismiss = useCallback((id: string, clientId: string) => {
    store.dismiss(id, clientId)
  }, [store])
  const readScreen = useCallback((id: string) => store.screen(id), [store])
  const readStyled = useCallback((id: string) => store.styledScreen(id), [store])
  const answer = useCallback((id: string, a: Answer) => store.answer(id, a), [store])
  const interrupt = useCallback((id: string) => store.interrupt(id), [store])
  const loadOptions = useCallback((source?: string) => store.spawnOptions(source), [store])
  const listDirs = useCallback((path: string) => store.subdirs(path), [store])
  // The open session's subagents, shared by its view, the sidebar and the
  // subagent page.
  const [agents, setAgents] = useState<{ sessionId: string; list: SubAgent[] } | null>(null)
  const selectedTool = sessions.find((s) => s.id === selected)?.tool
  useEffect(() => {
    if (!selected || selectedTool !== 'claude') return
    let live = true
    const load = () => {
      void store.agents(selected).then((list) => {
        if (live && list) setAgents({ sessionId: selected, list })
      })
    }
    load()
    const t = setInterval(load, agentsRefreshMs)
    return () => {
      live = false
      clearInterval(t)
    }
  }, [store, selected, selectedTool])
  const agentList = agents && agents.sessionId === selected ? agents.list : null
  const openAgent = useCallback((sessionId: string, agentId: string) => {
    history.pushState(null, '', agentPath(sessionId, agentId))
    setSelected(sessionId)
    setAgentRoute(agentId)
    setHistoryRoute(null)
    setUsageOpen(false)
    setWelcomeOpen(false)
    setSearchText('')
    setSearchQuery(null)
  }, [])
  const loadOverview = useCallback(() => store.overview(), [store])
  const pasteImage = useCallback((image: Blob) => store.paste(image), [store])
  const readChanges = useCallback((id: string, mode: 'uncommitted' | 'branch') => store.changes(id, mode), [store])
  const readFile = useCallback((id: string, path: string, known?: string) => store.readFile(id, path, known), [store])
  const typeKeys = useCallback((id: string, data: string, opts: { paste: boolean; shell: boolean }) => store.typeKeys(id, data, opts), [store])
  const goHome = useCallback(() => {
    history.pushState(null, '', '/')
    setSelected(null)
    setAgentRoute(null)
    setHistoryRoute(null)
    setUsageOpen(false)
    setWelcomeOpen(false)
    setSearchText('')
    setSearchQuery(null)
  }, [])
  const openHistory = useCallback((id: string | null) => {
    history.pushState(null, '', id ? `/history/${encodeURIComponent(id)}` : '/history')
    setSelected(null)
    setAgentRoute(null)
    setHistoryRoute({ id })
    setUsageOpen(false)
    setWelcomeOpen(false)
    setSearchText('')
    setSearchQuery(null)
  }, [])
  const loadConversations = useCallback(async () => {
    const r = await store.conversations()
    if (r.data) setConversations(r.data)
    return r
  }, [store])
  const loadRemote = useCallback(() => store.remoteSettings(), [store])
  const loadSources = useCallback(() => store.sources(), [store])
  const saveRemote = useCallback((s: RemoteSettings) => store.setRemoteSettings(s), [store])
  const catchUp = useCallback((id: string, since: number) => store.catchUp(id, since), [store])
  const loadCommands = useCallback((id: string) => store.commands(id), [store])
  const dismissSuggestion = useCallback((id: string) => {
    store.dismissSuggestion(id)
  }, [store])
  const exportConversation = useCallback((id: string) => {
    void store.exportConversation(id)
  }, [store])
  const openUsage = useCallback(() => {
    history.pushState(null, '', '/usage')
    setSelected(null)
    setAgentRoute(null)
    setHistoryRoute(null)
    setUsageOpen(true)
    setWelcomeOpen(false)
    setSearchText('')
    setSearchQuery(null)
  }, [])
  const openWelcome = useCallback(() => {
    setAutoWelcome(false)
    history.pushState(null, '', '/welcome')
    setSelected(null)
    setAgentRoute(null)
    setHistoryRoute(null)
    setUsageOpen(false)
    setWelcomeOpen(true)
    setSearchText('')
    setSearchQuery(null)
  }, [])
  const statsFeed = useMemo(() => ({ subscribe: store.subscribeStats, get: store.getStats }), [store])
  const loadSetup = useCallback(() => store.setup(), [store])
  const applySetup = useCallback((c: { shown: string[]; defaultTool: string }) => store.applySetup(c), [store])
  const readUsage = useCallback((days: number) => store.usage(days), [store])
  const readConversation = useCallback((id: string, before?: number) => store.conversationPage(id, before), [store])
  const owners = useMemo(() => sessionsByConversation(sessions), [sessions])
  // A conversation opened by URL still needs its listing for the header.
  const historyId = historyRoute?.id
  const needListing = Boolean(historyId) && conversations === null
  useEffect(() => {
    if (!needListing) return
    let live = true
    void store.conversations().then((r) => {
      if (live && r.data) setConversations(r.data)
    })
    return () => {
      live = false
    }
  }, [needListing, store])
  const readAgentTranscript = useCallback((id: string, agentId: string) => store.agentTranscript(id, agentId), [store])
  const spawn = useCallback((r: SpawnRequest) => store.spawn(r), [store])
  const act = useCallback((id: string, a: SessionAction) => store.act(id, a), [store])
  const modelOptions = useCallback((id: string) => store.modelOptions(id), [store])
  const setModel = useCallback((id: string, model: string, effort: string) => store.setModel(id, model, effort), [store])
  const openSpawn = useCallback((project: Project | null) => {
    setModal({ kind: 'spawn', initial: spawnDefaults(project, '', false) })
  }, [])
  const runSearch = useCallback((q: string, archived: boolean) => store.search(q, archived), [store])
  const around = useCallback((id: string, uuid: string) => store.around(id, uuid), [store])
  const openPath = useCallback(
    (id: string, ref: PathRef, app: OpenApp) => {
      void store.openPath(id, ref, app)
    },
    [store],
  )
  useEffect(() => {
    if (!toast) return
    const t = setTimeout(() => {
      store.clearToast(toast.id)
    }, 5000)
    return () => {
      clearTimeout(t)
    }
  }, [store, toast])

  if (conn.kind === 'unauthorized') return <NoToken />

  const session = sessions.find((s) => s.id === selected)
  // On a phone the list and a view take turns; a view is showing when a
  // session, search, history or usage is open.
  // The demo needs no setup, so the first-run checklist steps aside.
  const demo = conn.kind === 'open' && conn.demo === true
  const showWelcome = welcomeOpen && !(demo && autoWelcome)
  const mainActive = searchQuery !== null || usageOpen || showWelcome || historyRoute !== null || selected !== null
  const desktop = remoteInfo.remote ? undefined : desktopInvoke()
  return (
    <ViewPrefsContext.Provider value={viewPrefs}>
    <SpeakContext.Provider value={speakFetch}>
    <DictateContext.Provider value={dictate}>
    <SnippetsContext.Provider value={snippets}>
        <div className={mainActive ? 'desk show-main' : 'desk show-nav'}>
          <Sidebar
            state={data.sessions}
            conn={conn}
            groups={groups}
            acks={acks}
            seen={seen}
            conflicts={conflicts}
            attention={attention}
            view={view}
            onView={setView}
            selected={selected}
            onSelect={select}
            onStartManager={() => store.startManager()}
            onSetup={openWelcome}
            subagents={agentList}
            currentAgent={agentRoute}
            onOpenAgent={(id) => {
              if (selected) openAgent(selected, id)
            }}
            stats={viewPrefs.stats ? statsFeed : null}
            prefs={prefs}
            permission={permission}
            onPrefs={(p) => {
              store.setPrefs(p)
            }}
            onRequestPermission={() => {
              void store.requestPermission()
            }}
            onOpenSettings={() => {
              setSettingsOpen(true)
            }}
            search={searchText}
            onSearch={setSearchText}
            onNewSession={openSpawn}
            onNewGroup={() => {
              setModal({ kind: 'group' })
            }}
            onDeleteGroup={(path) => {
              setModal({ kind: 'deleteGroup', path, busy: false, error: null })
            }}
            onHome={goHome}
            onHistory={() => {
              openHistory(null)
            }}
            historyOpen={historyRoute !== null}
            onUsage={openUsage}
            usageOpen={usageOpen}
          />
          <div className="main-col">
            {mainActive && (
              <div className="mobile-bar">
                <button type="button" className="link-button" onClick={goHome}>
                  ‹ Sessions
                </button>
              </div>
            )}
            {searchQuery ? (
              <SearchView
                query={searchQuery}
                archived={searchArchived}
                onArchived={setSearchArchived}
                run={runSearch}
                around={around}
                openPath={openPath}
                readFile={readFile}
                onOpenSession={select}
                onClose={() => {
                  setSearchText('')
                  setSearchQuery(null)
                }}
              />
            ) : showWelcome ? (
              <Welcome
                state={data.sessions}
                load={loadSetup}
                apply={applySetup}
                onStartManager={() => store.startManager()}
                loadConversations={loadConversations}
                owners={owners}
                onResume={(c) => {
                  setModal({ kind: 'spawn', initial: resumeDefaults(c.id, c.directory ?? ''), resumeTitle: conversationTitle(c) })
                }}
                onAllConversations={() => {
                  openHistory(null)
                }}
                onNewSession={() => {
                  openSpawn(null)
                }}
                onOpenSettings={() => {
                  setSettingsOpen(true)
                }}
                extras={
                  <>
                    <div className="welcome-extra">
                      <NotifyControls
                        prefs={prefs}
                        permission={permission}
                        onPrefs={(p) => {
                          store.setPrefs(p)
                        }}
                        onRequestPermission={() => {
                          void store.requestPermission()
                        }}
                      />
                    </div>
                    {desktop && <StartAtLogin invoke={desktop} />}
                  </>
                }
                onDone={goHome}
              />
            ) : usageOpen ? (
              <UsageView load={readUsage} conversations={conversations} loadConversations={loadConversations} onOpenConversation={openHistory} />
            ) : historyRoute ? (
              historyRoute.id ? (
                <ConversationView
                  key={historyRoute.id}
                  id={historyRoute.id}
                  conversation={conversations?.find((c) => c.id === historyRoute.id)}
                  owner={owners.get(historyRoute.id)}
                  load={readConversation}
                  onBack={() => {
                    openHistory(null)
                  }}
                  onOpenSession={select}
                  onExport={exportConversation}
                  onResume={(c) => {
                    setModal({ kind: 'spawn', initial: resumeDefaults(c.id, c.directory ?? ''), resumeTitle: conversationTitle(c) })
                  }}
                />
              ) : (
                <HistoryList load={loadConversations} owners={owners} onOpen={openHistory} />
              )
            ) : selected && agentRoute ? (
              <SubagentPage
                key={`${selected}/${agentRoute}`}
                sessionId={selected}
                session={session}
                agentId={agentRoute}
                agents={agentList}
                readTranscript={readAgentTranscript}
                onBack={() => {
                  select(selected)
                }}
                onOpenAgent={(id) => {
                  openAgent(selected, id)
                }}
                sendMessage={(id, text) => store.messageAgent(selected, id, text)}
                stopAgent={(id) => store.stopAgent(selected, id)}
              />
            ) : selected ? (
              data.sessions ? (
                <SessionView
                  key={selected}
                  session={session}
                  sessionId={selected}
                  doc={data.docs[selected]}
                  pending={pending[selected] ?? noPending}
                  connected={conn.kind === 'open'}
                  insideSession={data.sessions.insideSession}
                  sourceDown={sourceDown(data.sessions, session)}
                  follow={follow}
                  unfollow={unfollow}
                  loadOlder={loadOlder}
                  send={send}
                  dismiss={dismiss}
                  readScreen={readScreen}
                  readStyled={readStyled}
                  answer={answer}
                  interrupt={interrupt}
                  loadOverview={loadOverview}
                  openPath={openPath}
                  groups={amGroups}
                  act={act}
                  modelOptions={modelOptions}
                  setModel={setModel}
                  seenMark={session?.agentSessionId ? seen[session.agentSessionId] : undefined}
                  agents={agentList}
                  onOpenAgent={(id) => {
                    openAgent(selected, id)
                  }}
                  readChanges={readChanges}
                  readFile={readFile}
                  typeKeys={typeKeys}
                  conflicts={selected ? (conflicts[selected] ?? []) : []}
                  sessions={sessions}
                  pasteImage={pasteImage}
                  exportConversation={exportConversation}
                  suggestion={suggestions[selected]}
                  catchUp={summaries.enabled ? catchUp : undefined}
                  dismissSuggestion={dismissSuggestion}
                loadCommands={loadCommands}
                />
              ) : (
                <main className="main">
                  <div className="empty">Loading sessions…</div>
                </main>
              )
            ) : (
              <Overview sessions={sessions} acks={acks} seen={seen} load={loadOverview} onOpen={select} />
            )}
          </div>
          {modal?.kind === 'spawn' && (
            <NewSession
              initial={modal.initial}
              resumeTitle={modal.resumeTitle}
              templates={templates}
              onSaveTemplate={(t) => {
                setTemplates((list) => upsertTemplate(list, t))
              }}
              directories={directories}
              sources={spawnSources(data.sessions)}
              listDirs={can(remoteInfo, 'local') ? listDirs : undefined}
              loadOptions={loadOptions}
              spawn={spawn}
              onStarted={(id) => {
                setModal(null)
                select(id)
              }}
              onClose={() => {
                setModal(null)
              }}
            />
          )}
          {modal?.kind === 'group' && (
            <NewGroup
              directories={directories[''] ?? []}
              create={(path, directory) => store.createGroup(path, directory)}
              onClose={() => {
                setModal(null)
              }}
            />
          )}
          {modal?.kind === 'deleteGroup' && (
            <ConfirmDialog
              title={`Delete group ${modal.path}?`}
              message="The group is removed. Sessions in it move to the root and keep running."
              confirm="Delete group"
              danger
              busy={modal.busy}
              error={modal.error}
              onConfirm={() => {
                setModal({ ...modal, busy: true })
                void store.deleteGroup(modal.path).then((error) => {
                  setModal(error ? { ...modal, busy: false, error } : null)
                })
              }}
              onClose={() => {
                setModal(null)
              }}
            />
          )}
          {toast && (
            <div className="toast" role="status">
              {toast.message}
            </div>
          )}
          {settingsOpen && (
            <Settings
              prefs={viewPrefs}
              onChange={setViewPrefs}
              snippets={snippets}
              onSnippets={setSnippets}
              templates={templates}
              onTemplates={setTemplates}
              summaries={summaries}
              onSummaries={setSummaries}
              loadRemote={loadRemote}
              saveRemote={saveRemote}
              rules={rules}
              onRules={(r) => {
                store.setRules(r)
              }}
              onOpenWelcome={() => {
                setSettingsOpen(false)
                openWelcome()
              }}
              speech={speech}
              loadSources={loadSources}
              sourceStatuses={data.sessions?.sources ?? []}
              onClose={() => {
                setSettingsOpen(false)
              }}
            />
          )}
          {switcher && (
            <Switcher
              sessions={sessions}
              acks={acks}
              onPick={select}
              onClose={() => {
                setSwitcher(false)
              }}
            />
          )}
        </div>
    </SnippetsContext.Provider>
    </DictateContext.Provider>
    </SpeakContext.Provider>
    </ViewPrefsContext.Provider>
  )
}

function NoToken() {
  return (
    <main className="shell">
      <h1>Agent Desk</h1>
      <p className="status warn">
        This page needs the link agent-desk printed when it started. Agent Desk makes a new token on every start.
      </p>
    </main>
  )
}
