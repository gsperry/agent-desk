import type { OpenApp } from './session-context'
import { useSyncExternalStore } from 'react'
import { apiFetch, connect, type Connection, type ConnectionState } from './api'
import { shouldNotify, statusMap, transitions, updateAcks, type Acks, type Transition } from './model/attention'
import { applyMessage, emptyData, prependOlder, setLoadingOlder, type AppData } from './model/docs'
import { expire, reconcile, type Pending } from './model/pending'
import { applyRules, loadRules, saveRules, type Rule, type Suggestion } from './model/rules'
import { baseline, loadSeen, markSeen, saveSeen, type Seen } from './model/seen'
import { parseSummaries, type SummarySettings } from './model/summaries'
import { defaultNotifier, type Notifier, type Permission } from './notify'
import { statAlerts, type Level } from './model/stats'
import type { RemoteSettings, RemoteStatus } from './components/RemoteAccess'
import type { Answer, CatchUp, Changes, Conversation, FileText, ModelOptions, ModelResult, SlashCommand, Item, Page, UsageReport, Screen, SearchResult, ServerMessage, SessionAction, SessionView, SetupReport, SourcesView, SpawnOptions, SpeechStatus, SystemStats, SpawnRequest, SubAgent, Summary } from './types'

export interface Prefs {
  notify: boolean
  notifyOnFinish: boolean
}

export interface StoreState {
  conn: ConnectionState
  data: AppData
  // pending holds replies per session until the transcript records them.
  pending: Record<string, Pending[]>
  acks: Acks
  prefs: Prefs
  permission: Permission
  // toast is a short message about an action that failed, such as opening
  // a file.
  toast: { message: string; id: number } | null
  seen: Seen
  rules: Rule[]
  // suggestions holds a rule's suggested reply per session until it is
  // sent, dismissed, or the session's status moves on.
  suggestions: Record<string, Suggestion>
}

const acksKey = 'agent-desk:acks'
const prefsKey = 'agent-desk:prefs'
// The server samples the system every 5 s.
const statsEvery = 5000

function readJSON<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key)
    return raw ? ({ ...fallback, ...(JSON.parse(raw) as object) }) : fallback
  } catch {
    return fallback
  }
}

const glyphs: Record<string, string> = { waiting: '◆', errored: '✕', finished: '●' }
const verbs: Record<string, string> = { waiting: 'is waiting for you', errored: 'hit an error', finished: 'finished its turn', idle: 'went idle' }

export interface SendRefusal {
  reason?: string
  message?: string
  error?: string
}

type Listener = () => void

export class Store {
  private state: StoreState
  private nextId = 0
  private prevStatuses: Record<string, string> | null = null
  private viewing: string | null = null
  private visible = true
  private readonly notifier: Notifier
  private onOpen: (sessionId: string) => void = () => undefined
  private listeners = new Set<Listener>()
  private connection: Connection | null = null
  private followed = new Set<string>()
  private readonly token: string
  // System stats live apart from the rest of the state, so their refresh
  // every few seconds re-renders only the sidebar block that shows them.
  private stats: SystemStats | null = null
  private statsListeners = new Set<Listener>()
  private statLevels = new Map<string, Level>()

  constructor(token: string, notifier: Notifier = defaultNotifier()) {
    this.token = token
    this.notifier = notifier
    this.state = {
      conn: { kind: 'connecting' },
      data: emptyData,
      pending: {},
      acks: readJSON<Acks>(acksKey, {}),
      prefs: readJSON<Prefs>(prefsKey, { notify: true, notifyOnFinish: false }),
      permission: notifier.permission(),
      toast: null,
      seen: loadSeen(localStorage),
      rules: loadRules(localStorage),
      suggestions: {},
    }
  }

  // markViewed records that the reader has looked at a conversation up to
  // its current activity and the last item on screen.
  markViewed(conv: string, at: string, seq: number) {
    this.setSeen(markSeen(this.state.seen, conv, at, seq))
  }

  private setSeen(seen: Seen) {
    if (seen === this.state.seen) return
    saveSeen(localStorage, seen)
    this.set({ ...this.state, seen })
  }

  // setOnOpen sets what a notification click does.
  setOnOpen(f: (sessionId: string) => void) {
    this.onOpen = f
  }

  // setViewing records which session is on screen and whether the page is
  // visible, which decides what counts as seen and what needs a notification.
  setViewing(sessionId: string | null, visible: boolean) {
    this.viewing = sessionId
    this.visible = visible
    this.refreshAcks()
  }

  private refreshAcks() {
    const sessions = this.state.data.sessions?.sessions ?? []
    const acks = updateAcks(this.state.acks, sessions, this.visible ? this.viewing : null)
    if (acks === this.state.acks) return
    localStorage.setItem(acksKey, JSON.stringify(acks))
    this.set({ ...this.state, acks })
  }

  setPrefs(prefs: Partial<Prefs>) {
    const next = { ...this.state.prefs, ...prefs }
    localStorage.setItem(prefsKey, JSON.stringify(next))
    this.set({ ...this.state, prefs: next })
  }

  setRules(rules: Rule[]) {
    saveRules(localStorage, rules)
    this.set({ ...this.state, rules })
  }

  dismissSuggestion(sessionId: string) {
    if (!(sessionId in this.state.suggestions)) return
    const rest = Object.fromEntries(Object.entries(this.state.suggestions).filter(([id]) => id !== sessionId))
    this.set({ ...this.state, suggestions: rest })
  }

  private runRules(list: Transition[]) {
    if (list.length === 0) return
    const out = applyRules(this.state.rules, list)
    const cleared = new Set(out.cleared)
    const suggestions = Object.fromEntries(Object.entries(this.state.suggestions).filter(([id]) => !cleared.has(id)))
    for (const sg of out.suggestions) suggestions[sg.sessionId] = sg
    this.set({ ...this.state, suggestions })
    if (this.notifier.permission() !== 'granted') return
    const { prefs } = this.state
    for (const { rule, transition: t } of out.notify) {
      // The general notification already covers it, or the reader is looking.
      if (prefs.notify && shouldNotify(t, { onFinish: prefs.notifyOnFinish })) continue
      if (this.visible && this.viewing === t.session.id) continue
      const s = t.session
      this.notifier.show(`${s.name} ${verbs[t.to] ?? t.to}`, `Rule: ${rule.name}`, `rule-${s.id}`, () => {
        this.onOpen(s.id)
      })
    }
  }

  async requestPermission() {
    const permission = await this.notifier.request()
    this.set({ ...this.state, permission })
    if (permission === 'granted') this.setPrefs({ notify: true })
  }

  private notifyTransitions(list: Transition[]) {
    const { prefs } = this.state
    if (!prefs.notify || this.notifier.permission() !== 'granted') return
    for (const t of list) {
      if (!shouldNotify(t, { onFinish: prefs.notifyOnFinish })) continue
      // The reader is already looking at it.
      if (this.visible && this.viewing === t.session.id) continue
      const s = t.session
      const where = [s.project.name, s.branch].filter(Boolean).join(' · ')
      this.notifier.show(`${glyphs[t.to] ?? ''} ${s.name} ${verbs[t.to] ?? t.to}`.trim(), where, s.id, () => {
        this.onOpen(s.id)
      })
    }
  }

  start() {
    const timer = setInterval(() => {
      this.expirePending()
    }, 5000)
    void this.pollStats()
    const statsTimer = setInterval(() => {
      void this.pollStats()
    }, statsEvery)
    this.connection = connect(
      this.token,
      (conn) => {
        this.set({ ...this.state, conn })
      },
      (msg) => {
        this.onMessage(msg)
      },
    )
    return () => {
      clearInterval(timer)
      clearInterval(statsTimer)
      this.connection?.close()
    }
  }

  getStats = () => this.stats

  subscribeStats = (l: Listener) => {
    this.statsListeners.add(l)
    return () => this.statsListeners.delete(l)
  }

  // pollStats reads the system stats and notifies when a disk or memory
  // turns critical, under the same switch as session notifications.
  async pollStats() {
    let st: SystemStats
    try {
      const res = await apiFetch(this.token, '/api/stats')
      if (!res.ok) return
      st = (await res.json()) as SystemStats
    } catch {
      return
    }
    this.stats = st
    for (const l of this.statsListeners) l()
    if (!st.supported) return
    const alerts = statAlerts(st, this.statLevels)
    if (!this.state.prefs.notify || this.notifier.permission() !== 'granted') return
    for (const a of alerts) this.notifier.show(a.title, a.body, a.tag, () => undefined)
  }

  private onMessage(msg: ServerMessage) {
    if (msg.type === 'hello') {
      for (const id of this.followed) this.connection?.send({ type: 'subscribe', sessionId: id })
    }
    const data = applyMessage(this.state.data, msg)
    if (data === this.state.data) return
    this.set({ ...this.state, data, pending: this.reconciled(data) })
    if (msg.type === 'sessions') {
      this.setSeen(baseline(this.state.seen, msg.state.sessions))
      const changes = transitions(this.prevStatuses, msg.state.sessions)
      this.notifyTransitions(changes)
      this.runRules(changes)
      this.prevStatuses = statusMap(msg.state.sessions)
      this.refreshAcks()
    }
  }

  private reconciled(data: AppData): Record<string, Pending[]> {
    let changed = false
    const next: Record<string, Pending[]> = {}
    for (const [id, list] of Object.entries(this.state.pending)) {
      const items = data.docs[id]?.items ?? []
      const r = reconcile(list, items)
      if (r !== list) changed = true
      if (r.length) next[id] = r
      else changed = true
    }
    return changed ? next : this.state.pending
  }

  private expirePending() {
    let changed = false
    const next: Record<string, Pending[]> = {}
    for (const [id, list] of Object.entries(this.state.pending)) {
      const e = expire(list, Date.now())
      if (e !== list) changed = true
      next[id] = e
    }
    if (changed) this.set({ ...this.state, pending: next })
  }

  private updatePending(sessionId: string, clientId: string, f: (p: Pending) => Pending | null) {
    const list = this.state.pending[sessionId] ?? []
    const next = list.flatMap((p) => {
      if (p.clientId !== clientId) return [p]
      const r = f(p)
      return r ? [r] : []
    })
    const others = Object.entries(this.state.pending).filter(([id]) => id !== sessionId)
    const pending = Object.fromEntries(next.length ? [...others, [sessionId, next]] : others)
    this.set({ ...this.state, pending })
  }

  // send shows the reply at once, then reports how delivery went. The
  // transcript confirms it later through reconcile.
  async send(sessionId: string, text: string): Promise<void> {
    const clientId = `c${String(++this.nextId)}`
    const entry: Pending = { clientId, sessionId, text, sentAt: Date.now(), state: 'sending' }
    this.set({ ...this.state, pending: { ...this.state.pending, [sessionId]: [...(this.state.pending[sessionId] ?? []), entry] } })
    let state: Pending['state'] = 'failed'
    let message: string | undefined
    let reason: string | undefined
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/send`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ text }),
      })
      const body = (await res.json().catch(() => ({}))) as { status?: string } & SendRefusal
      if (res.ok) state = body.status === 'maybe' ? 'maybe' : 'sent'
      else {
        message = body.message ?? body.error ?? `HTTP ${String(res.status)}`
        reason = body.reason
      }
    } catch (e) {
      message = errorText(e)
    }
    this.updatePending(sessionId, clientId, (p) => ({ ...p, state, message, reason, sentAt: Date.now() }))
    // The transcript may already hold the prompt.
    this.set({ ...this.state, pending: this.reconciled(this.state.data) })
  }

  // screen reads a session's live pane. A refusal comes back as message.
  async screen(sessionId: string): Promise<{ screen?: Screen; message?: string }> {
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/pane`)
      const body = (await res.json().catch(() => ({}))) as Screen & SendRefusal
      if (res.ok) return { screen: body }
      return { message: body.message ?? body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { message: errorText(e) }
    }
  }

  // answer replies to a dialog; it resolves to an error message or null.
  async answer(sessionId: string, answer: Answer): Promise<string | null> {
    return this.postAction(`/api/sessions/${encodeURIComponent(sessionId)}/answer`, answer)
  }

  async interrupt(sessionId: string): Promise<string | null> {
    return this.postAction(`/api/sessions/${encodeURIComponent(sessionId)}/interrupt`)
  }

  // postAction posts and resolves to an error message or null. A
  // network failure resolves too, so the caller's busy state always ends.
  private async postAction(path: string, body?: unknown): Promise<string | null> {
    try {
      const res = await apiFetch(
        this.token,
        path,
        body === undefined
          ? { method: 'POST' }
          : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) },
      )
      if (res.ok) return null
      const data = (await res.json().catch(() => ({}))) as SendRefusal
      return data.message ?? data.error ?? `HTTP ${String(res.status)}`
    } catch (e) {
      return errorText(e)
    }
  }

  private async post(path: string, body: unknown): Promise<{ data?: unknown; error?: string }> {
    try {
      const res = await apiFetch(this.token, path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      const data = (await res.json().catch(() => ({}))) as SendRefusal
      return res.ok ? { data } : { error: data.message ?? data.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // subdirs lists the folders in a directory under home, for the new
  // session form; nothing on failure.
  async subdirs(path: string): Promise<string[]> {
    try {
      const res = await apiFetch(this.token, `/api/dirs?${new URLSearchParams({ path }).toString()}`)
      if (!res.ok) return []
      return ((await res.json()) as { dirs?: string[] }).dirs ?? []
    } catch {
      return []
    }
  }

  async spawnOptions(source?: string): Promise<{ data?: SpawnOptions; error?: string }> {
    try {
      const res = await apiFetch(this.token, source ? `/api/spawn-options?source=${encodeURIComponent(source)}` : '/api/spawn-options')
      const data = (await res.json().catch(() => ({}))) as SpawnOptions & SendRefusal
      return res.ok ? { data } : { error: data.message ?? data.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // typeKeys sends what the user types in the interactive terminal (desk
  // only). shell confirms typing into a pane whose agent has exited.
  async typeKeys(sessionId: string, data: string, opts: { paste: boolean; shell: boolean }): Promise<{ error?: string; reason?: string }> {
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/terminal/keys`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ data, paste: opts.paste, shell: opts.shell }),
      })
      if (res.ok) return {}
      const body = (await res.json().catch(() => ({}))) as SendRefusal
      return { error: body.message ?? body.error ?? `HTTP ${String(res.status)}`, reason: body.reason }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // sources reads sources.json and the paste folder, for Settings.
  async sources(): Promise<SourcesView | null> {
    const res = await apiFetch(this.token, '/api/sources').catch(() => null)
    if (!res?.ok) return null
    return (await res.json()) as SourcesView
  }

  async speechStatus(): Promise<SpeechStatus> {
    try {
      const res = await apiFetch(this.token, '/api/speak')
      return res.ok ? ((await res.json()) as SpeechStatus) : { available: false }
    } catch {
      return { available: false }
    }
  }

  // speak asks the server to read text aloud and returns the MP3 audio.
  async speak(text: string): Promise<{ audio?: Blob; error?: string }> {
    try {
      const res = await apiFetch(this.token, '/api/speak', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ text }),
      })
      if (res.ok) return { audio: await res.blob() }
      const body = (await res.json().catch(() => ({}))) as { error?: string }
      return { error: body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  async setup(): Promise<{ data?: SetupReport; error?: string }> {
    try {
      const res = await apiFetch(this.token, '/api/setup')
      const data = (await res.json().catch(() => ({}))) as SetupReport & SendRefusal
      return res.ok ? { data } : { error: data.message ?? data.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  async applySetup(choice: { shown: string[]; defaultTool: string }): Promise<{ data?: SetupReport; error?: string }> {
    const r = await this.post('/api/setup', choice)
    return { data: r.data as SetupReport | undefined, error: r.error }
  }

  async spawn(req: SpawnRequest): Promise<{ data?: SessionView; error?: string }> {
    const r = await this.post('/api/sessions', req)
    return { data: r.data as SessionView | undefined, error: r.error }
  }

  async act(sessionId: string, action: SessionAction): Promise<string | null> {
    const r = await this.post(`/api/sessions/${encodeURIComponent(sessionId)}/action`, action)
    return r.error ?? null
  }

  // modelOptions reads what the session's Claude Code model picker offers.
  async modelOptions(sessionId: string): Promise<{ data?: ModelOptions; error?: string }> {
    const r = await this.post(`/api/sessions/${encodeURIComponent(sessionId)}/model/options`, {})
    return { data: r.data as ModelOptions | undefined, error: r.error }
  }

  // setModel changes the session's model and effort for this session only.
  async setModel(sessionId: string, model: string, effort: string): Promise<{ data?: ModelResult; error?: string }> {
    const r = await this.post(`/api/sessions/${encodeURIComponent(sessionId)}/model`, { model, effort })
    return { data: r.data as ModelResult | undefined, error: r.error }
  }

  async createGroup(path: string, directory: string): Promise<string | null> {
    return (await this.post('/api/groups', { path, directory })).error ?? null
  }

  async deleteGroup(path: string): Promise<string | null> {
    return (await this.post('/api/groups/delete', { path })).error ?? null
  }

  async changes(sessionId: string, mode: Changes['mode']): Promise<{ data?: Changes; error?: string }> {
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/changes?mode=${mode}`)
      const body = (await res.json().catch(() => ({}))) as Changes & SendRefusal
      return res.ok ? { data: body } : { error: body.message ?? body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // readFile reads a text file for the viewer. With known, an unchanged
  // file comes back without its text.
  async readFile(sessionId: string, path: string, known?: string): Promise<{ file?: FileText; error?: string; reason?: string }> {
    const params = new URLSearchParams({ path })
    if (known) params.set('known', known)
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/file?${params.toString()}`)
      const body = (await res.json().catch(() => ({}))) as FileText & SendRefusal
      return res.ok ? { file: body } : { error: body.message ?? body.error ?? `HTTP ${String(res.status)}`, reason: body.reason }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // paste stores an image for the composer and returns its path.
  async paste(image: Blob): Promise<{ path?: string; error?: string }> {
    try {
      const res = await apiFetch(this.token, '/api/paste', { method: 'POST', body: image })
      const body = (await res.json().catch(() => ({}))) as { path?: string; error?: string }
      return res.ok ? { path: body.path } : { error: body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  async conflicts(): Promise<Record<string, { path: string; others: string[] }[]> | null> {
    const res = await apiFetch(this.token, '/api/conflicts').catch(() => null)
    if (!res?.ok) return null
    return ((await res.json()) as { conflicts: Record<string, { path: string; others: string[] }[]> }).conflicts
  }

  // conversations lists every Claude Code conversation on disk.
  async conversations(): Promise<{ data?: Conversation[]; error?: string }> {
    try {
      const res = await apiFetch(this.token, '/api/conversations')
      const body = (await res.json().catch(() => ({}))) as { conversations?: Conversation[]; error?: string }
      return res.ok && body.conversations ? { data: body.conversations } : { error: body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // styledScreen reads the agent's screen with color, for the read-only
  // terminal view.
  async styledScreen(sessionId: string): Promise<{ screen?: string; message?: string }> {
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/terminal`)
      const body = (await res.json().catch(() => ({}))) as { screen?: string } & SendRefusal
      return res.ok ? { screen: body.screen ?? '' } : { message: body.message ?? body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { message: errorText(e) }
    }
  }

  // remoteSettings reads the remote access settings and listener status,
  // on the desk.
  async remoteSettings(): Promise<{ data?: RemoteSettings; status?: RemoteStatus; available: boolean; error?: string }> {
    try {
      const res = await apiFetch(this.token, '/api/remote')
      const body = (await res.json().catch(() => ({}))) as { available?: boolean; settings?: RemoteSettings; status?: RemoteStatus; error?: string }
      if (!res.ok) return { available: true, error: body.error ?? `HTTP ${String(res.status)}` }
      return { data: body.settings, status: body.status, available: body.available !== false }
    } catch (e) {
      return { available: true, error: errorText(e) }
    }
  }

  async setRemoteSettings(s: RemoteSettings): Promise<{ data?: RemoteSettings; status?: RemoteStatus; error?: string }> {
    const r = await this.post('/api/remote', s)
    const body = r.data as { settings?: RemoteSettings; status?: RemoteStatus } | undefined
    return { data: body?.settings, status: body?.status, error: r.error }
  }

  private commandCache = new Map<string, Promise<SlashCommand[]>>()

  // commands lists the slash commands a session accepts, fetched once per
  // session per page load.
  commands(sessionId: string): Promise<SlashCommand[]> {
    let p = this.commandCache.get(sessionId)
    if (!p) {
      p = apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/commands`)
        .then(async (res) => (res.ok ? ((await res.json()) as { commands: SlashCommand[] }).commands : []))
        .catch(() => [])
      this.commandCache.set(sessionId, p)
    }
    return p
  }

  // catchUp asks the user's Claude Code CLI for a summary of what happened
  // after since, with the model in the summary settings. It spends tokens,
  // so the server refuses it until summaries are turned on; a settings save
  // still on its way is waited for.
  async catchUp(sessionId: string, since: number): Promise<{ data?: CatchUp; error?: string }> {
    await this.summarySaving
    const r = await this.post(`/api/sessions/${encodeURIComponent(sessionId)}/summary`, { since })
    return { data: r.data as CatchUp | undefined, error: r.error }
  }

  private summarySaving: Promise<unknown> = Promise.resolve()

  // summarySettings reads whether summaries are on and their model.
  async summarySettings(): Promise<SummarySettings | null> {
    try {
      const res = await apiFetch(this.token, '/api/summaries')
      return res.ok ? parseSummaries(await res.text()) : null
    } catch {
      return null
    }
  }

  // saveSummarySettings saves them on the server, which is what allows a
  // summary.
  async saveSummarySettings(s: SummarySettings): Promise<string | null> {
    const saving = this.post('/api/summaries', s)
    this.summarySaving = saving
    const r = await saving
    return r.error ?? null
  }

  // usage totals tokens, time and reported cost over the last days days.
  async usage(days: number): Promise<{ data?: UsageReport; error?: string }> {
    try {
      const res = await apiFetch(this.token, `/api/usage?days=${String(days)}`)
      const body = (await res.json().catch(() => ({}))) as UsageReport & { error?: string }
      return res.ok ? { data: body } : { error: body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  // conversationPage reads a conversation's newest items, or those before
  // a sequence number.
  async conversationPage(id: string, before?: number): Promise<{ data?: Page; error?: string }> {
    const params = new URLSearchParams()
    if (before !== undefined) params.set('before', String(before))
    try {
      const res = await apiFetch(this.token, `/api/conversations/${encodeURIComponent(id)}/transcript?${params.toString()}`)
      const body = (await res.json().catch(() => ({}))) as Page & { error?: string }
      return res.ok ? { data: body } : { error: body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  async overview(): Promise<Record<string, Summary> | null> {
    const res = await apiFetch(this.token, '/api/overview').catch(() => null)
    if (!res?.ok) return null
    return ((await res.json()) as { summaries: Record<string, Summary> }).summaries
  }

  async agents(sessionId: string): Promise<SubAgent[] | null> {
    const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/agents`).catch(() => null)
    if (!res?.ok) return null
    return ((await res.json()) as { agents: SubAgent[] }).agents
  }

  // messageAgent sends a message to a running subagent; it returns why it
  // was refused, or null once Claude Code has queued it.
  async messageAgent(sessionId: string, agentId: string, text: string): Promise<string | null> {
    const r = await this.post(`/api/sessions/${encodeURIComponent(sessionId)}/agents/${encodeURIComponent(agentId)}/message`, { text })
    return r.error ?? null
  }

  // stopAgent stops a running subagent; it returns why it was refused, or
  // null.
  async stopAgent(sessionId: string, agentId: string): Promise<string | null> {
    const r = await this.post(`/api/sessions/${encodeURIComponent(sessionId)}/agents/${encodeURIComponent(agentId)}/stop`, {})
    return r.error ?? null
  }

  async agentTranscript(sessionId: string, agentId: string): Promise<Item[] | null> {
    const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/agents/${encodeURIComponent(agentId)}/transcript`).catch(
      () => null,
    )
    if (!res?.ok) return null
    return ((await res.json()) as { items: Item[] }).items
  }

  async search(query: string, archived: boolean): Promise<{ result?: SearchResult; error?: string }> {
    const params = new URLSearchParams({ q: query })
    if (archived) params.set('archived', '1')
    try {
      const res = await apiFetch(this.token, `/api/search?${params.toString()}`)
      const body = (await res.json().catch(() => ({}))) as SearchResult & { error?: string }
      return res.ok ? { result: body } : { error: body.error ?? `HTTP ${String(res.status)}` }
    } catch (e) {
      return { error: errorText(e) }
    }
  }

  async around(sessionId: string, uuid: string): Promise<Page | null> {
    const params = new URLSearchParams({ around: uuid })
    const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/transcript?${params.toString()}`).catch(() => null)
    if (!res?.ok) return null
    return (await res.json()) as Page
  }

  async openPath(sessionId: string, ref: { path: string; line?: number }, app: OpenApp) {
    const res = await apiFetch(this.token, '/api/open', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ sessionId, path: ref.path, line: ref.line ?? 0, app: app === 'browser' ? 'browser' : '' }),
    }).catch(() => null)
    if (res?.ok) return
    const body = res ? ((await res.json().catch(() => ({}))) as SendRefusal) : {}
    this.showToast(body.message ?? body.error ?? 'Could not open the file.')
  }

  // exportConversation downloads a conversation as Markdown.
  async exportConversation(id: string) {
    const res = await apiFetch(this.token, `/api/conversations/${encodeURIComponent(id)}/export`).catch(() => null)
    if (!res?.ok) {
      this.showToast(res?.status === 404 ? 'Claude Code has not saved this conversation yet.' : 'Could not export the conversation.')
      return
    }
    const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? 'conversation.md'
    const url = URL.createObjectURL(await res.blob())
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    setTimeout(() => {
      URL.revokeObjectURL(url)
    }, 10_000)
  }

  showToast(message: string) {
    this.set({ ...this.state, toast: { message, id: ++this.nextId } })
  }

  clearToast(id: number) {
    if (this.state.toast?.id === id) this.set({ ...this.state, toast: null })
  }

  dismiss(sessionId: string, clientId: string) {
    this.updatePending(sessionId, clientId, () => null)
  }

  follow(sessionId: string) {
    if (this.followed.has(sessionId)) return
    this.followed.add(sessionId)
    this.connection?.send({ type: 'subscribe', sessionId })
  }

  unfollow(sessionId: string) {
    if (!this.followed.delete(sessionId)) return
    this.connection?.send({ type: 'unsubscribe', sessionId })
  }

  async loadOlder(sessionId: string) {
    const doc = this.state.data.docs[sessionId]
    const first = doc?.items[0]
    if (!doc || !first || !doc.hasMore || doc.loadingOlder) return
    this.set({ ...this.state, data: setLoadingOlder(this.state.data, sessionId, true) })
    try {
      const res = await apiFetch(this.token, `/api/sessions/${encodeURIComponent(sessionId)}/transcript?before=${String(first.seq)}&limit=300`)
      if (!res.ok) throw new Error(String(res.status))
      const page = (await res.json()) as Page
      this.set({ ...this.state, data: prependOlder(this.state.data, page, first.seq) })
    } catch {
      this.set({ ...this.state, data: setLoadingOlder(this.state.data, sessionId, false) })
    }
  }

  async startManager(): Promise<string | null> {
    return this.postAction('/api/manager/start')
  }

  getState = () => this.state

  subscribe = (l: Listener) => {
    this.listeners.add(l)
    return () => this.listeners.delete(l)
  }

  private set(next: StoreState) {
    this.state = next
    for (const l of this.listeners) l()
  }
}

export function useStore(store: Store): StoreState {
  return useSyncExternalStore(store.subscribe, store.getState)
}

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
