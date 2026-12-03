import { describe, expect, it } from 'vitest'
import type { Panel } from '../types'
import { panelButtons } from './panel'

const panel = (hints: Panel['hints']): Panel => ({ footer: '', hints, fingerprint: 'f' })

describe('panelButtons', () => {
  it('turns the /mcp footer into arrows, Enter and Esc', () => {
    const p = panel([
      { label: '↑/↓ to navigate', keys: ['Up', 'Down'] },
      { label: 'Enter to view', keys: ['Enter'] },
      { label: 'Esc to close', keys: ['Escape'] },
    ])
    expect(panelButtons(p)).toEqual([
      { key: 'Up', text: '↑', title: '↑ to navigate' },
      { key: 'Down', text: '↓', title: '↓ to navigate' },
      { key: 'Enter', text: 'Enter · view', title: 'Enter to view' },
      { key: 'Escape', text: 'Esc · close', title: 'Esc to close' },
    ])
  })

  it('leaves out hints it does not press, and repeats', () => {
    const p = panel([
      { label: '↓ to navigate', keys: ['Down'] },
      { label: '↑ to switch tabs', keys: ['Up'] },
      { label: '/ to search' },
      { label: 't to sort' },
      { label: 'Space to toggle', keys: ['Space'] },
      { label: 'Esc to go back', keys: ['Escape'] },
    ])
    expect(panelButtons(p).map((b) => b.text)).toEqual(['↓ · navigate', '↑ · switch tabs', 'Space · toggle', 'Esc · go back'])
  })
})
