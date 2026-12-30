import { describe, expect, it } from 'vitest'
import { dirname, insideDir, isMarkdown, joinPath, linkTarget, oneLinePerRow, opensInBrowser, slug } from './fileview'

describe('joinPath', () => {
  it.each([
    ['/a/b', 'c.md', '/a/b/c.md'],
    ['/a/b', './c.md', '/a/b/c.md'],
    ['/a/b', '../c.md', '/a/c.md'],
    ['/a/b', '../../../c.md', '/c.md'],
    ['/a/b', '/etc/hosts', '/etc/hosts'],
    ['docs', '../README.md', 'README.md'],
    ['', '../x.md', '../x.md'],
    ['/a', 'b//c/./d.md', '/a/b/c/d.md'],
  ])('%s + %s', (dir, rel, want) => {
    expect(joinPath(dir, rel)).toBe(want)
  })
})

describe('dirname', () => {
  it.each([
    ['/a/b/c.md', '/a/b'],
    ['/c.md', '/'],
    ['c.md', ''],
    ['docs/c.md', 'docs'],
  ])('%s', (path, want) => {
    expect(dirname(path)).toBe(want)
  })
})

describe('linkTarget', () => {
  const from = '/repo/docs/plan.md'
  it.each([
    ['https://example.com/x', { kind: 'external', href: 'https://example.com/x' }],
    ['mailto:a@example.com', { kind: 'external', href: 'mailto:a@example.com' }],
    ['javascript:alert(1)', { kind: 'none' }],
    ['#rule-changes', { kind: 'anchor', id: 'rule-changes' }],
    ['../README.md', { kind: 'file', ref: { path: '/repo/README.md' } }],
    ['design/a%20b.md#intro', { kind: 'file', ref: { path: '/repo/docs/design/a b.md' } }],
    ['../cmd/main.go#L12', { kind: 'file', ref: { path: '/repo/cmd/main.go', line: 12 } }],
    ['?x=1', { kind: 'none' }],
    ['', { kind: 'none' }],
    [undefined, { kind: 'none' }],
  ])('%s', (href, want) => {
    expect(linkTarget(from, href)).toEqual(want)
  })
})

describe('linkTarget in a transcript', () => {
  it.each([
    ['/home/dev/notes/plan.md', { path: '/home/dev/notes/plan.md' }],
    ['/home/dev/My%20notes/plan.md', { path: '/home/dev/My notes/plan.md' }],
    ['docs/plan.md', { path: 'docs/plan.md' }],
    ['../other/plan.md', { path: '../other/plan.md' }],
    ['~/plan.md', { path: '~/plan.md' }],
    ['src/main.go:12', { path: 'src/main.go', line: 12 }],
    ['src/main.go:12:4', { path: 'src/main.go', line: 12 }],
    ['src/main.go#L7', { path: 'src/main.go', line: 7 }],
  ])('%s', (href, ref) => {
    expect(linkTarget('', href)).toEqual({ kind: 'file', ref })
  })
})

describe('opensInBrowser', () => {
  it.each([
    [{ path: '/a/page.html' }, true],
    [{ path: 'OLD.HTM' }, true],
    [{ path: '/a/page.html', line: 3 }, false],
    [{ path: '/a/page.html.md' }, false],
    [{ path: '/a/html' }, false],
  ])('%j', (ref, want) => {
    expect(opensInBrowser(ref)).toBe(want)
  })
})

describe('slug', () => {
  it.each([
    ['Rule changes', 'rule-changes'],
    ['GCP and Okta setup', 'gcp-and-okta-setup'],
    ['M7: Orchestrator oversight (done)', 'm7-orchestrator-oversight-done'],
    ['  Café  ', 'café'],
  ])('%s', (text, want) => {
    expect(slug(text)).toBe(want)
  })
})

describe('insideDir', () => {
  const dir = '/Users/me/repo'
  it.each([
    ['docs/plan.md', true],
    ['./go.mod', true],
    ['/Users/me/repo/README.md', true],
    ['/Users/me/repo-other/README.md', false],
    ['../secrets.txt', false],
    ['docs/../../x', false],
    ['/etc/hosts', false],
    ['~/repo/README.md', false],
  ])('%s', (path, want) => {
    expect(insideDir(path, dir)).toBe(want)
  })

  it('needs a directory', () => {
    expect(insideDir('a.md', undefined)).toBe(false)
  })
})

describe('isMarkdown', () => {
  it('finds Markdown by extension', () => {
    expect(isMarkdown('README.md')).toBe(true)
    expect(isMarkdown('notes.MARKDOWN')).toBe(true)
    expect(isMarkdown('main.go')).toBe(false)
  })
})

describe('oneLinePerRow', () => {
  it('drops the newlines between line spans only', () => {
    const html = '<pre class="shiki"><code><span class="line"><span style="x">a\nb</span></span>\n<span class="line"></span></code></pre>'
    expect(oneLinePerRow(html)).toBe('<pre class="shiki"><code><span class="line"><span style="x">a\nb</span></span><span class="line"></span></code></pre>')
  })
})
