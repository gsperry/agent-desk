// Mirrors of the backend JSON (internal/hub and internal/transcript).

// interrupted is Agent Desk's own: a working Claude session whose turn the
// user interrupted, now waiting at its prompt for what to do instead.
export type Status = 'starting' | 'working' | 'waiting' | 'interrupted' | 'finished' | 'idle' | 'errored' | 'dead'

export interface Project {
  key: string
  name: string
  root?: string
  kind: 'group' | 'repo' | 'dir'
}

export interface SessionView {
  // id is agent-manager's for a local session, <source>.<id> for another
  // source's.
  id: string
  // source names a non-local source, such as a container; absent is local.
  source?: string
  name: string
  tool: string
  group: string
  directory: string
  status: Status | (string & {})
  running: boolean
  archived: boolean
  branch?: string
  environment?: string
  agentSessionId?: string
  project: Project
  lastActivity?: string
}

export interface GroupView {
  path: string
  directory?: string
}

// SourceStatus is an agent-manager other than the local one, such as one
// in a container, and how its last snapshot went.
export interface SourceStatus {
  name: string
  state: 'connecting' | 'available' | 'unavailable'
  managerAwake: boolean
  error?: string
  retryAt?: string
  groups?: GroupView[]
}

export interface State {
  managerAwake: boolean
  insideSession: boolean
  error?: { kind: 'not_installed' | 'failed'; message: string }
  sessions: SessionView[]
  groups?: GroupView[]
  sources?: SourceStatus[]
}

// SourcesView is sources.json as Settings shows it (desk only).
export interface SourcesView {
  path: string
  config: { pasteDir?: string; sources: { name: string; prefix: string[]; projects: string }[] }
  error?: string
  pasteDir: string
}

export type ItemKind =
  | 'user'
  | 'peer'
  | 'notice'
  | 'compact_summary'
  | 'text'
  | 'thinking'
  | 'tool_use'
  | 'tool_result'
  | 'image'
  | 'system'
  | 'compact_boundary'
  | 'attachment'
  | 'meta'
  | 'raw'

export interface Item {
  seq: number
  kind: ItemKind
  uuid?: string
  time?: string
  messageId?: string
  sidechain?: boolean
  label?: string
  text?: string
  preamble?: string
  tool?: { id: string; name: string; input?: unknown }
  result?: { toolUseId: string; content: string; isError?: boolean; truncated?: boolean; detail?: unknown }
  meta?: Record<string, unknown>
  raw?: string
}

export type DocStatus = 'ok' | 'pending' | 'gone' | 'unsupported' | 'unknown_session'

export interface Page {
  sessionId: string
  status: DocStatus
  path?: string
  items: Item[]
  hasMore: boolean
}

export type ServerMessage =
  | { type: 'hello'; version: string; demo?: boolean }
  | { type: 'sessions'; state: State }
  | { type: 'transcript.page'; page: Page }
  | { type: 'transcript.append'; sessionId: string; items: Item[] }
  | { type: 'error'; message: string }

export interface DialogOption {
  index: number
  label: string
  selected: boolean
  /** The number on screen; Next has none. */
  number?: number
  free?: boolean
  // answered marks the question's current answer, on returning to it.
  answered?: boolean
  // text is what a free option's field already holds, such as an answer
  // typed before going back to the question.
  text?: string
  /** Set on checkbox options; true when ticked. */
  checked?: boolean
  /** Moves a several-answer question on. */
  next?: boolean
  /** The dimmer text under the label. */
  description?: string
}

export interface Dialog {
  question?: string
  options: DialogOption[]
  footer: string
  // fingerprint identifies the dialog as drawn, apart from its cursor.
  fingerprint: string
  /** Several answers: Enter ticks a checkbox and Next moves on. */
  multi?: boolean
  /** The tabs of a prompt with several questions. */
  // current is the question showing, when the screen's colors tell.
  steps?: { label: string; done?: boolean; submit?: boolean; current?: boolean }[]
}

// Panel is a full-screen view a slash command opened (/mcp, /config…),
// with the keys its footer offers.
export interface Panel {
  title?: string
  footer: string
  hints: { label: string; keys?: string[] }[]
  fingerprint: string
}

export interface Screen {
  text: string
  dialog?: Dialog
  panel?: Panel
}

// An answer carries the fingerprint of the dialog it was given for; the
// server refuses it on any other.
export type Answer = AnswerAction & { fingerprint?: string }

type AnswerAction =
  | { action: 'choose'; index: number; label: string }
  | { action: 'text'; index: number; label: string; text: string }
  | { action: 'key'; key: 'Up' | 'Down' | 'Enter' | 'Escape' }
  // step moves to the previous (Left) or next (Right) question of a prompt
  // with several.
  | { action: 'step'; key: 'Left' | 'Right' }
  // tab moves straight to the question at index, named label.
  | { action: 'tab'; index: number; label: string }
  // panel presses one key a panel's footer offers.
  | { action: 'panel'; key: string }

export interface SearchHit {
  sessionId: string
  sessionName: string
  project: string
  archived?: boolean
  uuid: string
  kind: ItemKind
  tool?: string
  time?: string
  snippet: string
}

export interface SearchResult {
  query: string
  hits: SearchHit[]
  truncated: boolean
  searched: number
}

export interface SpawnOptions {
  tools: string[]
  defaultTool: string
  worktreeDefault: boolean
  groups: GroupView[]
  // home is the folder ~/ stands for.
  home?: string
}

export interface SpawnRequest {
  name: string
  tool: string
  group: string
  directory: string
  worktree: boolean
  prompt: string
  model: string
  effort: string
  // resume is a saved Claude Code conversation to reopen.
  resume?: string
  // source is the agent-manager to start it in; absent is local.
  source?: string
}

export type SessionAction =
  | { action: 'kill' | 'revive' | 'archive' | 'restore' }
  | { action: 'move'; group: string }
  | { action: 'rename'; name: string }

// ModelChoice is a model Claude Code's picker offers, with the effort levels
// it takes, lowest first.
export interface ModelChoice {
  label: string
  description?: string
  current?: boolean
  efforts: string[]
  defaultEffort?: string
}

export interface ModelOptions {
  models: ModelChoice[]
}

// ModelResult is what a model change came to: Applied is Claude Code's own
// words, Pending says it is asking the user to confirm the switch.
export interface ModelResult {
  applied?: string
  pending?: boolean
}

export interface SubAgent {
  id: string
  toolUseId: string
  type: string
  description: string
  depth: number
  model?: string
  status: 'running' | 'completed' | 'failed' | 'stopped' | (string & {})
  started?: string
  lastActivity?: string
}

export interface Summary {
  activity?: string
  activityKind?: 'tool' | 'reply' | 'prompt' | (string & {})
  lastReply?: string
  lastPrompt?: string
  promptAt?: string
  contextTokens?: number
  model?: string
  updated?: string
  // activeAgents counts subagents that wrote to their transcripts lately.
  activeAgents?: number
}

export interface ChangedFile {
  path: string
  oldPath?: string
  status: 'modified' | 'added' | 'deleted' | 'renamed' | 'untracked' | (string & {})
  added: number
  removed: number
  binary?: boolean
  hunks: { oldStart: number; oldLines: number; newStart: number; newLines: number; lines: string[] }[]
}

// FileText is a text file read for the viewer. Version changes with the
// file; an unchanged file comes back without its text.
export interface FileText {
  path: string
  version: string
  text?: string
  unchanged?: boolean
}

export interface Changes {
  repo: string
  branch: string
  mode: 'uncommitted' | 'branch'
  base?: string
  files: ChangedFile[]
  truncated?: boolean
}

// Conversation is a Claude Code transcript on disk, whether or not
// agent-manager runs it.
export interface Conversation {
  id: string
  directory?: string
  branch?: string
  title?: string
  firstPrompt?: string
  started?: string
  modified: string
  size: number
}

export interface UsageTokens {
  input: number
  output: number
  cacheRead: number
  cacheWrite: number
}

export interface UsageBucket extends UsageTokens {
  replies: number
  prompts: number
  workingMs: number
  waitingMs: number
  costUSD: number
}

export interface UsageReport {
  from: string
  to: string
  totals: UsageBucket
  days: (UsageBucket & { day: string })[]
  models: (UsageTokens & { model: string })[]
  conversations: (UsageBucket & { id: string; subagentTokens: number; last?: string })[]
  files: number
}

// CatchUp is a catch-up summary written by the user's Claude Code CLI.
export interface CatchUp {
  text: string
  model: string
  inputTokens: number
  outputTokens: number
  costUSD: number
  items: number
  cached?: boolean
}

// SlashCommand is a slash command a session's CLI accepts.
export interface SlashCommand {
  name: string
  description?: string
  argumentHint?: string
  aliases?: string[]
  kind: 'builtin' | 'command' | 'skill'
  source?: string
}

export interface SetupProgram {
  name: string
  found: boolean
}

// SetupReport is the welcome screen's checklist from GET /api/setup.
export interface SetupReport {
  programs: SetupProgram[]
  clis: string[]
  shown: string[]
  defaultTool: string
  settingsError?: string
}

// SystemStats is GET /api/stats: the computer's load, memory, swap and the
// free space on the filesystems holding home and session directories.
export interface SystemStats {
  supported: boolean
  at: string
  cpu: { load: [number, number, number]; cores: number }
  memory: { total: number; available: number; pressure?: 'normal' | 'warn' | 'critical' | '' }
  swap: { total: number; used: number }
  disks: { mount: string; total: number; free: number }[]
}

// SpeechStatus is GET /api/speak: whether read aloud is available here,
// and through which service. It never carries the key.
export interface SpeechStatus {
  available: boolean
  provider?: string
  voice?: string
  problem?: string
}
