import { describe, expect, it } from 'vitest'

// Every text field keeps its value as typed (see asTyped.ts). This reads
// the components' source, so a field in a dialog no test opens is covered.
const sources = import.meta.glob<string>(['./*.tsx', '../render/*.tsx'], { query: '?raw', import: 'default', eager: true })

const notText = new Set(['checkbox', 'radio', 'file', 'range', 'color', 'hidden', 'button', 'submit'])

function fieldsWithout(source: string): string[] {
  const missing: string[] = []
  for (const m of source.matchAll(/<(input|textarea)\b([^>]*?)(\/?>)/gs)) {
    const tag = m[2] ?? ''
    const type = /\btype="([a-z]+)"/.exec(tag)?.[1]
    if (m[1] === 'input' && type && notText.has(type)) continue
    if (!tag.includes('{...asTyped}')) missing.push(m[0].slice(0, 80))
  }
  return missing
}

describe('text fields', () => {
  it('finds the components', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(20)
  })

  it.each(Object.entries(sources).filter(([, s]) => /<(input|textarea)\b/.test(s)))('%s keeps every field as typed', (_, source) => {
    expect(fieldsWithout(source)).toEqual([])
  })

  it('catches a field without it', () => {
    expect(fieldsWithout('<input value={x} onChange={f} /><input type="checkbox" /><textarea {...asTyped} />')).toHaveLength(1)
  })
})
