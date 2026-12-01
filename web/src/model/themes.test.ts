import { describe, expect, it } from 'vitest'
import css from '../styles.css?raw'
import initScript from '../../public/theme.js?raw'
import { darkThemes, lightThemes, resolveTheme, type DarkTheme, type LightTheme } from './themes'

// palettes reads each theme's tokens from styles.css, so the checks below
// cover what ships.
function palettes(): Record<string, Record<string, string>> {
  const out: Record<string, Record<string, string>> = {}
  for (const m of css.matchAll(/:root\[data-theme='([a-z]+)'\]\s*\{([^}]*)\}/g)) {
    const id = m[1] ?? ''
    const tokens: Record<string, string> = {}
    for (const t of (m[2] ?? '').matchAll(/--([a-z0-9-]+):\s*(#[0-9a-f]{6})\s*;/gi)) tokens[t[1] ?? ''] = (t[2] ?? '').toLowerCase()
    out[id] = tokens
  }
  return out
}

function luminance(hex: string): number {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 0.2126 * (c[0] ?? 0) + 0.7152 * (c[1] ?? 0) + 0.0722 * (c[2] ?? 0)
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return ((hi ?? 0) + 0.05) / ((lo ?? 0) + 0.05)
}

const ids = [...lightThemes, ...darkThemes].map((t) => t.id)
const all = palettes()

// Pairs of foreground, background and the WCAG ratio they need: 4.5 for
// text, 3 for status glyphs and other marks.
const checks: [string, string, number][] = [
  ['text', 'bg', 4.5],
  ['text', 'bg-side', 4.5],
  ['text', 'surface', 4.5],
  ['text', 'surface-2', 4.5],
  ['text', 'card', 4.5],
  ['text', 'code-bg', 4.5],
  ['dim', 'bg', 4.5],
  ['dim', 'bg-side', 4.5],
  ['dim', 'card', 4.5],
  ['dim', 'surface', 4.5],
  ['subtle', 'bg', 4.5],
  ['subtle', 'bg-side', 4.5],
  ['accent', 'bg', 4.5],
  ['accent', 'card', 4.5],
  ['on-accent', 'accent-fill', 4.5],
  ['error', 'bg', 4.5],
  ['error', 'card', 4.5],
  ['add-fg', 'add-bg', 4.5],
  ['del-fg', 'del-bg', 4.5],
  ['warn', 'warn-bg', 4.5],
  ['text', 'warn-bg', 4.5],
  ['text', 'error-bg', 4.5],
  ['text', 'info-bg', 4.5],
  ['ok', 'bg', 4.5],
  ['on-status', 'waiting', 4.5],
  ['working', 'bg', 3],
  ['working', 'bg-side', 3],
  ['waiting', 'bg', 3],
  ['waiting', 'bg-side', 3],
  ['finished', 'bg', 3],
  ['finished', 'bg-side', 3],
  ['idle', 'bg', 3],
  ['idle', 'bg-side', 3],
  ['error', 'bg-side', 3],
]

describe('themes', () => {
  it('every theme in the pickers has a palette, and every palette sets the same colors', () => {
    expect(Object.keys(all).sort()).toEqual([...ids].sort())
    const names = Object.keys(all.paper ?? {}).sort()
    expect(names.length).toBeGreaterThan(25)
    for (const id of ids) expect(Object.keys(all[id] ?? {}).sort(), id).toEqual(names)
  })

  it.each(ids)('%s is readable', (id) => {
    const p = all[id] ?? {}
    const failures = checks
      .map(([fg, bg, need]) => ({ fg, bg, need, got: contrast(p[fg] ?? '#000000', p[bg] ?? '#000000') }))
      .filter((c) => c.got < c.need)
      .map((c) => `${c.fg} on ${c.bg}: ${c.got.toFixed(2)} < ${String(c.need)}`)
    expect(failures).toEqual([])
  })

  it('keeps a working session apart from links', () => {
    for (const id of ids) {
      const p = all[id] ?? {}
      const [a, w] = [p.accent ?? '', p.working ?? ''].map((h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)))
      const distance = Math.hypot(...(a ?? []).map((v, i) => v - ((w ?? [])[i] ?? 0)))
      expect(distance, id).toBeGreaterThan(40)
    }
  })
})

describe('resolveTheme', () => {
  const prefs = (theme: 'system' | 'light' | 'dark', lightTheme: LightTheme = 'paper', darkTheme: DarkTheme = 'ember') => ({ theme, lightTheme, darkTheme })
  it.each([
    [prefs('system'), false, 'paper', 'light'],
    [prefs('system'), true, 'ember', 'dark'],
    [prefs('light', 'classic'), true, 'classic', 'light'],
    [prefs('dark', 'paper', 'graphite'), false, 'graphite', 'dark'],
    [prefs('system', 'classic', 'slate'), true, 'slate', 'dark'],
  ] as const)('%j with system dark %s', (p, systemDark, id, mode) => {
    expect(resolveTheme(p, systemDark)).toEqual({ id, mode })
  })
})

// public/theme.js applies the theme before the page draws; it must pick
// what resolveTheme picks.
describe('theme.js', () => {
  function run(stored: string | null, systemDark: boolean): { theme: string | null; mode: string | null } {
    const attrs: Record<string, string> = {}
    const fakeWindow = { matchMedia: () => ({ matches: systemDark }) }
    const fakeStorage = { getItem: () => stored }
    const fakeDocument = { documentElement: { setAttribute: (k: string, v: string) => (attrs[k] = v) } }
    // eslint-disable-next-line @typescript-eslint/no-implied-eval
    const script = new Function('window', 'localStorage', 'document', initScript) as (w: unknown, s: unknown, d: unknown) => void
    script(fakeWindow, fakeStorage, fakeDocument)
    return { theme: attrs['data-theme'] ?? null, mode: attrs['data-mode'] ?? null }
  }

  const modes = ['system', 'light', 'dark'] as const
  for (const theme of modes)
    for (const lightTheme of lightThemes.map((t) => t.id))
      for (const darkTheme of darkThemes.map((t) => t.id))
        for (const systemDark of [false, true])
          it(`${theme} ${lightTheme} ${darkTheme} ${String(systemDark)}`, () => {
            const want = resolveTheme({ theme, lightTheme, darkTheme }, systemDark)
            expect(run(JSON.stringify({ theme, lightTheme, darkTheme }), systemDark)).toEqual({ theme: want.id, mode: want.mode })
          })

  it('falls back to the defaults for missing, unknown or broken prefs', () => {
    expect(run(null, true)).toEqual({ theme: 'ember', mode: 'dark' })
    expect(run(null, false)).toEqual({ theme: 'paper', mode: 'light' })
    expect(run(JSON.stringify({ theme: 'dark', darkTheme: 'neon' }), false)).toEqual({ theme: 'ember', mode: 'dark' })
    expect(run('{', false)).toEqual({ theme: 'paper', mode: 'light' })
  })
})
