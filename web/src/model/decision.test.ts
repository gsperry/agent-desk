import { describe, expect, it } from 'vitest'
import type { Item } from '../types'
import { openDecision, withDecision } from './decision'

const input = {
  question: 'Should the gate be green?',
  background: 'The old paint is peeling.',
  options: [
    { label: 'Paint it green', effect: 'It matches the fence.' },
    { label: 'Paint it blue', effect: 'It stands out.' },
  ],
  recommended: 1,
  why: 'It needs no other change.',
}

let seq = 0
const item = (kind: Item['kind'], extra: Partial<Item> = {}): Item => ({ seq: seq++, kind, ...extra })
const call = (id: string, name = 'mcp__pane__show_decision', args: unknown = input) =>
  item('tool_use', { tool: { id, name, input: args } })
const result = (id: string, isError = false) => item('tool_result', { result: { toolUseId: id, content: 'ok', isError } })
const user = (text: string) => item('user', { text })

describe('openDecision', () => {
  const shown = [call('d1'), result('d1')]

  it('reads the decision from the tool call', () => {
    expect(openDecision(shown)).toEqual({
      id: 'd1',
      question: input.question,
      background: input.background,
      options: [
        { letter: 'A', label: 'Paint it green', effect: 'It matches the fence.' },
        { letter: 'B', label: 'Paint it blue', effect: 'It stands out.' },
      ],
      recommended: 0,
      why: input.why,
    })
  })

  it.each<[string, Item[], string | undefined]>([
    ['stays while the user asks about it', [...shown, user('How much paint?'), item('text', { text: 'One tin.' })], 'd1'],
    ['closes on an answer', [...shown, user('My decision: A. Paint it green (…)')], undefined],
    ['closes on an answer below other words', [...shown, user('Thanks.\nMy decision: A. Paint it green (…)')], undefined],
    ['closes when the agent hides it', [...shown, call('h', 'mcp__pane__hide_decision', {}), result('h')], undefined],
    ["ignores another server's hide", [...shown, call('h', 'mcp__other__hide_decision', {}), result('h')], 'd1'],
    ['a newer decision replaces it', [...shown, call('d2'), result('d2')], 'd2'],
    ['a refused brief shows nothing', [call('d1'), result('d1', true)], undefined],
    ['a refused rewrite keeps the one shown', [...shown, call('d2'), result('d2', true)], 'd1'],
    ['a call still running shows nothing', [call('d1')], undefined],
    ['another tool', [call('d1', 'mcp__pane__show_chart'), result('d1')], undefined],
    ['another input shape', [call('d1', undefined, { question: 'Why?', options: 'A or B' }), result('d1')], undefined],
    ['one option', [call('d1', undefined, { ...input, options: [{ label: 'Only' }] }), result('d1')], undefined],
    ["a subagent's call", shown.map((i) => ({ ...i, sidechain: true })), undefined],
  ])('%s', (_name, items, want) => {
    expect(openDecision(items)?.id).toBe(want)
  })

  it('drops a recommendation that names no option', () => {
    expect(openDecision([call('d', undefined, { ...input, recommended: 9 }), result('d')])?.recommended).toBeUndefined()
  })
})

describe('withDecision', () => {
  const d = openDecision([call('d1'), result('d1')])
  if (!d) throw new Error('expected a decision')
  const a = 'My decision: A. Paint it green (Should the gate be green?)'
  const b = 'My decision: B. Paint it blue (Should the gate be green?)'

  it.each([
    ['an empty box', '', 0, a],
    ['changing the choice', a, 1, b],
    ['keeps typed words', 'Start on Saturday.', 0, `Start on Saturday.\n${a}`],
    ['keeps typed words when changing', `Start on Saturday.\n${a}`, 1, `Start on Saturday.\n${b}`],
    ['no such option', 'draft', 5, 'draft'],
  ])('%s', (_name, draft, index, want) => {
    expect(withDecision(draft, d, index)).toBe(want)
  })
})
