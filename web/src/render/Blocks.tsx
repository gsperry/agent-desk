import { Component, memo, useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { pinKey } from '../model/pins'
import { riskyCommand } from '../model/filter'
import { bashFiles } from '../model/diff'
import { groupSteps, groupSummary } from '../model/groups'
import { toolCategory } from '../model/viewprefs'
import { formatDuration, unknownTypes, type Block, type Step } from '../model/transcript'
import { useAgentLinks } from '../agents-context'
import { usePins } from '../pins-context'
import { useViewPrefs } from '../viewprefs-context'
import { player, useSpeak } from '../speech'
import type { Item } from '../types'
import { Markdown } from './Markdown'
import { ToolCall } from './ToolCall'

function time(item: Item): string {
  if (!item.time) return ''
  const d = new Date(item.time)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

export const BlockView = memo(function BlockView({ block, live }: { block: Block; live: boolean }) {
  return (
    <BlockBoundary block={block}>
      <BlockBody block={block} live={live} />
    </BlockBoundary>
  )
})

// BlockBoundary shows a block that fails to draw as an unrecognized event,
// so one odd record never blanks the whole transcript.
class BlockBoundary extends Component<{ block: Block; children: ReactNode }, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  componentDidCatch(error: Error) {
    console.error('Agent Desk could not draw a transcript block', error)
  }

  componentDidUpdate(prev: { block: Block }) {
    if (this.state.failed && prev.block !== this.props.block) this.setState({ failed: false })
  }

  render() {
    if (!this.state.failed) return this.props.children
    let raw: string
    try {
      raw = JSON.stringify(this.props.block, null, 2)
    } catch {
      raw = this.props.block.kind
    }
    return <RawEvent item={{ seq: -1, kind: 'raw', label: `could not draw a ${this.props.block.kind} block`, raw }} />
  }
}

function BlockBody({ block, live }: { block: Block; live: boolean }) {
  switch (block.kind) {
    case 'user':
      return <UserPrompt item={block.item} />
    case 'peer':
      if (block.item.label === 'handback') return <SubagentReport item={block.item} />
      return (
        <section className="card peer">
          <header className="card-head">Message from another agent</header>
          <Markdown text={block.item.text ?? ''} />
        </section>
      )
    case 'notice':
      return <Notice item={block.item} />
    case 'compact':
      return <Compact summary={block.summary} />
    case 'turn':
      return <Turn steps={block.steps} durationMs={block.durationMs} live={live} />
    case 'system':
      return <SystemLine item={block.item} />
    case 'image':
      return <p className="notice">Image attached ({block.item.label ?? 'image'})</p>
    case 'raw':
      return <RawEvent item={block.item} />
    case 'unknown':
      return <UnknownRecords items={block.items} />
  }
}

// PinButton pins a prompt or reply when the view keeps pins.
function PinButton({ item }: { item: Item }) {
  const pins = usePins()
  if (!pins || !pinKey(item)) return null
  const on = pins.isPinned(item)
  return (
    <button
      type="button"
      className={on ? 'pin-button pinned' : 'pin-button'}
      aria-label={on ? 'Unpin' : 'Pin'}
      aria-pressed={on}
      title={on ? 'Unpin' : 'Pin'}
      onClick={() => {
        pins.toggle(item)
      }}
    >
      📌
    </button>
  )
}

// SpeakButton reads a reply aloud with the text-to-speech service the
// owner configured; it shows only while one is available here.
function SpeakButton({ item }: { item: Item }) {
  const speak = useSpeak()
  const st = useSyncExternalStore(player.subscribe, player.get)
  const key = item.uuid ?? `seq-${String(item.seq)}`
  const mine = st.key === key
  const busy = mine && st.phase !== null
  useEffect(() => {
    if (!busy) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') player.stop()
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('keydown', onKey)
    }
  }, [busy])
  if (!speak || !item.text?.trim()) return null
  const label = mine && st.phase === 'loading' ? 'Preparing audio…' : mine && st.phase === 'playing' ? 'Stop reading' : 'Read aloud (uses your text-to-speech credits)'
  return (
    <>
      <button
        type="button"
        className={['speak-button', busy && 'active', mine && st.error && 'failed'].filter(Boolean).join(' ')}
        aria-label={mine && st.phase ? 'Stop reading' : 'Read aloud'}
        aria-pressed={busy}
        title={label}
        onClick={() => {
          if (busy) player.stop()
          else player.play(key, item.text ?? '', speak)
        }}
      >
        {mine && st.phase === 'loading' ? '…' : busy ? '■' : '🔊'}
      </button>
      {mine && st.error && (
        <p className="speak-error" role="status">
          {st.error}
        </p>
      )}
    </>
  )
}

// Prompts longer than this are clamped until expanded.
const longPromptLines = 12
const longPromptChars = 1500

function UserPrompt({ item }: { item: Item }) {
  const [showPreamble, setShowPreamble] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const text = item.text ?? ''
  const long = text.length > longPromptChars || text.split('\n').length > longPromptLines
  const queued = item.meta?.queued === true
  return (
    <section className="card user" data-pin={pinKey(item) ?? undefined}>
      <header className="card-head">
        <span>You</span>
        {queued && <span className="chip">queued</span>}
        {item.preamble && (
          <button
            type="button"
            className="chip chip-button"
            onClick={() => {
              setShowPreamble(!showPreamble)
            }}
          >
            agent-manager note
          </button>
        )}
        <span className="card-time">{time(item)}</span>
        <PinButton item={item} />
      </header>
      {showPreamble && <p className="preamble">{item.preamble}</p>}
      <div className={long && !expanded ? 'prompt-text clamped' : 'prompt-text'}>{text}</div>
      {long && (
        <button
          type="button"
          className="link-button"
          onClick={() => {
            setExpanded(!expanded)
          }}
        >
          {expanded ? 'Show less' : `Show all (${String(text.split('\n').length)} lines)`}
        </button>
      )}
    </section>
  )
}

const noticeLabels: Record<string, string> = {
  command: 'Command',
  'command-output': 'Command output',
  'task-notification': 'Background task',
  interrupted: 'Interrupted',
  'bash-input': 'Shell',
  'bash-output': 'Shell output',
}

function Notice({ item }: { item: Item }) {
  const failed = item.label === 'bash-output' && item.meta?.stderr === true
  const label = failed ? 'Shell error' : (noticeLabels[item.label ?? ''] ?? item.label ?? 'Notice')
  const text = item.text ?? ''
  if (item.label === 'bash-output' && text === '') {
    return (
      <p className="notice">
        <span className="notice-label">{label}</span> <span className="muted">no output</span>
      </p>
    )
  }
  if (failed) return <Expandable className="notice notice-error" label={label} summary={summarize(text)} body={<pre className="notice-body">{text}</pre>} />
  if (item.label === 'command' || item.label === 'interrupted' || item.label === 'bash-input') {
    return (
      <p className="notice">
        <span className="notice-label">{label}</span> <code>{text}</code>
      </p>
    )
  }
  return <Expandable className="notice" label={label} summary={summarize(text)} body={<pre className="notice-body">{text}</pre>} />
}

// SubagentReport is a background subagent's final report, folded to one
// line like a finished task, with a link to the subagent's transcript.
function SubagentReport({ item }: { item: Item }) {
  const links = useAgentLinks()
  const agent = typeof item.meta?.agent === 'string' ? item.meta.agent : 'subagent'
  const taskId = typeof item.meta?.taskId === 'string' ? item.meta.taskId : undefined
  const text = item.text ?? ''
  const first = text.split('\n').map((l) => l.replace(/^[#>*\-\s]+|[*`_]/g, '').trim()).find(Boolean) ?? ''
  return (
    <div className="subagent-report">
      <Expandable
        className="notice"
        label={`Report from ${agent}`}
        summary={first.length > 140 ? first.slice(0, 140) + '…' : first}
        body={
          <div className="subagent-report-body">
            <Markdown text={text} />
          </div>
        }
      />
      {taskId && links?.has(taskId) && (
        <button
          type="button"
          className="link-button subagent-report-link"
          onClick={() => {
            links.open(taskId)
          }}
        >
          View transcript
        </button>
      )}
    </div>
  )
}

// summarize pulls a readable line out of tagged notification text.
function summarize(text: string): string {
  const tagged = /<summary>([\s\S]*?)<\/summary>/.exec(text) ?? /<status>([\s\S]*?)<\/status>/.exec(text)
  const line = (tagged?.[1] ?? text.replace(/<[^>]+>/g, ' ')).trim().split('\n', 1)[0] ?? ''
  return line.length > 140 ? line.slice(0, 140) + '…' : line
}

function Compact({ summary }: { summary?: Item }) {
  return (
    <div className="compact">
      <div className="compact-rule">
        <span>Conversation compacted</span>
      </div>
      {summary && <Expandable className="compact-summary" label="Summary of earlier conversation" summary="" body={<Markdown text={summary.text ?? ''} />} />}
    </div>
  )
}

const systemLabels: Record<string, string> = {
  away_summary: 'While you were away',
  local_command: 'Command',
  informational: 'Note',
  scheduled_task_fire: 'Scheduled task',
}

function SystemLine({ item }: { item: Item }) {
  const error = item.label === 'api_error' || item.meta?.level === 'error'
  const detail = item.text ?? (item.meta?.error ? JSON.stringify(item.meta.error) : '')
  return (
    <p className={error ? 'notice notice-error' : 'notice'}>
      <span className="notice-label">{error ? 'API error' : (systemLabels[item.label ?? ''] ?? (item.label ?? 'system').replace(/_/g, ' '))}</span> {detail}
    </p>
  )
}

function RawEvent({ item }: { item: Item }) {
  return <Expandable className="raw" label="Unrecognized event" summary={item.label ?? ''} body={<pre className="notice-body">{item.raw}</pre>} />
}

// unknownShown caps the records listed when the line is opened.
const unknownShown = 50

// UnknownRecords is one line for the bookkeeping records this version does
// not read yet, usually ones a newer Claude Code added. They are kept, not
// dropped: opening the line lists each type and the records themselves.
function UnknownRecords({ items }: { items: Item[] }) {
  const types = unknownTypes(items)
  const summary = types.map((t) => (t.count > 1 ? `${t.type} ×${String(t.count)}` : t.type)).join(', ')
  const shown = items.slice(0, unknownShown)
  return (
    <Expandable
      className="notice unknown-records"
      label={`${String(items.length)} record${items.length === 1 ? '' : 's'} not read yet`}
      summary={summary}
      body={
        <pre className="notice-body">
          {shown.map((it) => it.raw).join('\n')}
          {items.length > shown.length ? `\n… ${String(items.length - shown.length)} more` : ''}
        </pre>
      }
    />
  )
}

interface ExpandableProps {
  className: string
  label: string
  summary: string
  body: ReactNode
  defaultOpen?: boolean
}

function Expandable({ className, label, summary, body, defaultOpen = false }: ExpandableProps) {
  const [open, setOpen] = useState(defaultOpen)
  return (
    <div className={className}>
      <button
        type="button"
        className="expand-row"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
      >
        <span className="chevron">{open ? '▾' : '▸'}</span>
        <span className="notice-label">{label}</span>
        <span className="expand-summary">{summary}</span>
      </button>
      {open && body}
    </div>
  )
}

function Turn({ steps, durationMs, live }: { steps: Step[]; durationMs?: number; live: boolean }) {
  const prefs = useViewPrefs()
  const keepAlone = (s: Extract<Step, { kind: 'tool' }>) => {
    const name = s.use.tool?.name ?? ''
    if (s.result?.result?.isError) return true
    if (name === 'Bash' && bashFiles(s.result?.result?.detail).files.length > 0) return true
    const cat = toolCategory(name)
    return cat !== 'edits' && prefs.collapse[cat] === 'open'
  }
  return (
    <section className="turn">
      {groupSteps(steps, keepAlone).map((s, i) =>
        s.kind === 'group' ? (
          <ToolGroup key={stepKey(s.steps[0] as Step, i)} steps={s.steps} live={live} />
        ) : (
          <StepView key={stepKey(s, i)} step={s} live={live} />
        ),
      )}
      {durationMs !== undefined && <p className="turn-foot">Worked for {formatDuration(durationMs)}</p>}
    </section>
  )
}

// ToolGroup is a run of exploring steps folded into one line, with any
// risky command, failure or running step shown on the line.
function ToolGroup({ steps, live }: { steps: Step[]; live: boolean }) {
  const [open, setOpen] = useState(false)
  let risky: string | null = null
  let failed = 0
  let running = false
  for (const s of steps) {
    if (s.kind !== 'tool') continue
    if (s.result?.result?.isError) failed++
    if (!s.result && live) running = true
    const input = s.use.tool?.input
    if (!risky && s.use.tool?.name === 'Bash' && typeof input === 'object' && input !== null) {
      const cmd = (input as Record<string, unknown>).command
      risky = typeof cmd === 'string' ? riskyCommand(cmd) : null
    }
  }
  return (
    <div className={`tool-group${risky ? ' tool-risky' : ''}`}>
      <button
        type="button"
        className="tool-group-row"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
      >
        <span className="chevron">{open ? '▾' : '▸'}</span>
        <span className="tool-group-summary">{groupSummary(steps)}</span>
        {risky && (
          <span className="risk-badge" title={`Risky: ${risky}`}>
            ⚠ {risky}
          </span>
        )}
        {failed > 0 && <span className="tool-group-failed">{failed} failed</span>}
        {running && <span className="tool-state">…</span>}
      </button>
      {open && (
        <div className="tool-group-steps">
          {steps.map((s, i) => (
            <StepView key={stepKey(s, i)} step={s} live={live} />
          ))}
        </div>
      )}
    </div>
  )
}

function stepKey(s: Step, i: number): string {
  return s.kind === 'tool' ? `u${String(s.use.seq)}` : `s${String(s.item.seq)}-${String(i)}`
}

function StepView({ step, live }: { step: Step; live: boolean }) {
  const prefs = useViewPrefs()
  switch (step.kind) {
    case 'text':
      return (
        <div className="pinnable" data-pin={pinKey(step.item) ?? undefined}>
          <PinButton item={step.item} />
          <SpeakButton item={step.item} />
          <Markdown text={step.item.text ?? ''} />
        </div>
      )
    case 'thinking': {
      const ms = step.item.meta?.durationMs
      // An empty thought under a second has nothing to tell the reader.
      if (!step.item.text && (typeof ms !== 'number' || ms < 1000)) return null
      const label = typeof ms === 'number' && ms >= 1000 ? `Thought for ${formatDuration(ms)}` : 'Thought'
      if (!step.item.text) return <p className="thinking">{label}</p>
      return (
        <Expandable
          className="thinking"
          label={label}
          summary=""
          body={<Markdown text={step.item.text} />}
          defaultOpen={prefs.collapse.thinking === 'open'}
        />
      )
    }
    case 'tool':
      return <ToolCall use={step.use} result={step.result} live={live} />
    case 'orphan_result':
      return (
        <Expandable
          className="notice"
          label="Tool result"
          summary="for a call outside the loaded history"
          body={<pre className="notice-body">{step.item.result?.content}</pre>}
        />
      )
    case 'raw':
      return <RawEvent item={step.item} />
  }
}
