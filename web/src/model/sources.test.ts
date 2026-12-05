import { describe, expect, it } from 'vitest'
import type { SessionView, State } from '../types'
import { retryIn, sourceBanner, sourceDown, sourceOf, spawnSources } from './sources'

const session = (source?: string): SessionView => ({
  id: source ? `${source}.a1` : 'a1',
  source,
  name: 'w',
  tool: 'claude',
  group: '',
  directory: '/work',
  status: 'idle',
  running: true,
  archived: false,
  project: { key: 'k', name: 'n', kind: 'dir' },
})

const state: State = {
  managerAwake: true,
  insideSession: false,
  sessions: [],
  sources: [
    { name: 'ctr1', state: 'available', managerAwake: true },
    { name: 'ctr2', state: 'unavailable', managerAwake: false, error: 'container ctr2 is not running', retryAt: '2026-12-04T10:00:08Z' },
    { name: 'ctr3', state: 'connecting', managerAwake: false },
  ],
}

describe('sources', () => {
  it('finds a session source and says when it is down', () => {
    expect(sourceOf(state, session())).toBeUndefined()
    expect(sourceOf(state, session('ctr1'))?.state).toBe('available')
    expect(sourceDown(state, session())).toBeNull()
    expect(sourceDown(state, session('ctr1'))).toBeNull()
    expect(sourceDown(state, session('ctr3'))).toBeNull()
    expect(sourceDown(state, session('ctr2'))).toBe('ctr2 is unavailable: container ctr2 is not running')
  })

  it('counts down to the retry', () => {
    const src = state.sources?.[1]
    if (!src) throw new Error('no source')
    expect(retryIn(src, Date.parse('2026-12-04T10:00:00Z'))).toBe(8)
    expect(retryIn(src, Date.parse('2026-12-04T10:00:30Z'))).toBe(1)
    expect(sourceBanner(src, Date.parse('2026-12-04T10:00:05Z'))).toBe(
      'ctr2 is unavailable: container ctr2 is not running. Retrying in 3 s. Its sessions below may be out of date.',
    )
  })

  it('offers this Mac and the sources that answer for new sessions', () => {
    expect(spawnSources(state)).toEqual(['', 'ctr1'])
    expect(spawnSources(null)).toEqual([''])
  })
})

describe('blockedReason with sources', () => {
  it('blocks only local sessions when Agent Desk runs inside an agent-manager pane', async () => {
    const { blockedReason } = await import('./compose')
    expect(blockedReason(session(), true, true)).toContain('inside an agent-manager session')
    expect(blockedReason(session('ctr1'), true, true)).toBeNull()
    expect(blockedReason(session('ctr2'), true, false, undefined, 'ctr2 is unavailable')).toBe('ctr2 is unavailable.')
  })
})
