import type { Item } from '../types'

// A plugin can show a decision in a pane beside Claude Code's chat and end
// the turn, so the session rests at its prompt while the user reads and
// asks about it. The tool call holds the whole decision, so it is read from
// the transcript, never from the split screen.
//
// The convention: an MCP tool named show_decision with a question, options
// (label and effect) and optionally background, a recommended option from 1
// and why; hide_decision on the same server closes it; a prompt holding
// "My decision: " answers it.
export interface Decision {
  // id is the tool call's id.
  id: string
  question: string
  background: string
  options: { letter: string; label: string; effect: string }[]
  // recommended indexes options.
  recommended?: number
  why: string
}

const answerPrefix = 'My decision: '
const toolName = /^(mcp__.+__)(show|hide)_decision$/

function str(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

function parse(id: string, raw: unknown): Decision | null {
  if (typeof raw !== 'object' || raw === null) return null
  const input = raw as Record<string, unknown>
  const question = str(input.question)
  if (!question || !Array.isArray(input.options)) return null
  const options: Decision['options'] = []
  for (const o of input.options as unknown[]) {
    const { label, effect } = (typeof o === 'object' && o !== null ? o : {}) as Record<string, unknown>
    if (!str(label)) return null
    options.push({ letter: String.fromCharCode(65 + options.length), label: str(label), effect: str(effect) })
  }
  if (options.length < 2 || options.length > 26) return null
  const n = typeof input.recommended === 'number' ? input.recommended - 1 : -1
  return { id, question, background: str(input.background), options, recommended: options[n] ? n : undefined, why: str(input.why) }
}

// openDecision is the decision waiting for the user: the last one shown,
// until it is answered or closed. A call that failed, such as a brief the
// plugin refused, or has no result yet, shows nothing.
export function openDecision(items: Item[]): Decision | null {
  const calls = new Map<string, { server: string; show: boolean; input: unknown }>()
  let open: { server: string; decision: Decision } | null = null
  for (const it of items) {
    if (it.sidechain) continue
    if (it.kind === 'tool_use' && it.tool) {
      const m = toolName.exec(it.tool.name)
      if (m) calls.set(it.tool.id, { server: m[1] ?? '', show: m[2] === 'show', input: it.tool.input })
    } else if (it.kind === 'tool_result' && it.result && !it.result.isError) {
      const call = calls.get(it.result.toolUseId)
      if (!call) continue
      if (call.show) {
        const decision = parse(it.result.toolUseId, call.input)
        if (decision) open = { server: call.server, decision }
      } else if (open?.server === call.server) {
        open = null
      }
    } else if (it.kind === 'user' && answersDecision(it.text ?? '')) {
      open = null
    }
  }
  return open?.decision ?? null
}

export function answersDecision(text: string): boolean {
  return text.includes(answerPrefix)
}

// withDecision puts an answer in a draft, replacing one chosen before and
// keeping anything else the user typed.
export function withDecision(draft: string, d: Decision, index: number): string {
  const o = d.options[index]
  if (!o) return draft
  const answer = `${answerPrefix}${o.letter}. ${o.label} (${d.question})`.replace(/\s+/g, ' ')
  const rest = draft
    .split('\n')
    .filter((l) => !l.startsWith(answerPrefix))
    .join('\n')
    .trimEnd()
  return rest.trim() ? `${rest}\n${answer}` : answer
}
