import { describe, expect, it } from 'vitest'
import css from '../styles.css?raw'

// An unclosed rule silently nests every later rule inside it, so the
// styles after it stop applying without any build error.
describe('styles.css', () => {
  it('closes every rule it opens', () => {
    const code = css.replace(/\/\*[\s\S]*?\*\//g, '').replace(/'[^'\n]*'|"[^"\n]*"/g, '')
    let depth = 0
    let line = 1
    for (const ch of code) {
      if (ch === '\n') line++
      if (ch === '{') depth++
      if (ch === '}') depth--
      expect(depth, `unbalanced brace near line ${String(line)}`).toBeGreaterThanOrEqual(0)
    }
    expect(depth).toBe(0)
  })
})
