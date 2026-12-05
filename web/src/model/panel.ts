import type { Panel } from '../types'

const keyText: Record<string, string> = { Up: '↑', Down: '↓', Left: '←', Right: '→', Enter: 'Enter', Escape: 'Esc', Space: 'Space', Tab: 'Tab' }

export interface PanelButton {
  key: string
  text: string
  title: string
}

// panelButtons turns a panel's footer into buttons, one per key, in the
// footer's order: arrows as arrows, titled with what they do; any other key
// with its action, as "Enter · view". Hints Agent Desk does not press (a
// letter shortcut, a search box) have no button.
export function panelButtons(panel: Panel): PanelButton[] {
  const out: PanelButton[] = []
  const seen = new Set<string>()
  for (const h of panel.hints) {
    const keys = h.keys ?? []
    const action = h.label.split(' to ').slice(1).join(' to ')
    for (const key of keys) {
      if (seen.has(key)) continue
      seen.add(key)
      const text = keyText[key] ?? key
      out.push(keys.length > 1 ? { key, text, title: `${text} to ${action}` } : { key, text: `${text} · ${action}`, title: h.label })
    }
  }
  return out
}
