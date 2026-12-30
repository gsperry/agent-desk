import type { PathRef } from './paths'

// The viewer colors code up to this size; larger files show plain.
export const highlightLimit = 200_000

export function isMarkdown(path: string): boolean {
  return /\.(md|markdown|mdx)$/i.test(path)
}

export function isHtml(path: string): boolean {
  return /\.html?$/i.test(path)
}

// opensInBrowser reports a link to an HTML page, which is meant to be read
// as a page. One that names a line is about its source.
export function opensInBrowser(ref: PathRef): boolean {
  return isHtml(ref.path) && ref.line === undefined
}

// dirname returns the folder part of a path, or '' for a bare name.
export function dirname(path: string): string {
  const i = path.lastIndexOf('/')
  return i < 0 ? '' : i === 0 ? '/' : path.slice(0, i)
}

// joinPath resolves rel against dir, folding . and .. segments.
export function joinPath(dir: string, rel: string): string {
  const abs = rel.startsWith('/')
  const parts = (abs ? rel : `${dir}/${rel}`).split('/')
  const out: string[] = []
  for (const p of parts) {
    if (p === '' || p === '.') continue
    if (p === '..') {
      if (out.length && out[out.length - 1] !== '..') out.pop()
      else if (!abs && !dir.startsWith('/')) out.push('..')
      continue
    }
    out.push(p)
  }
  const lead = abs || dir.startsWith('/') ? '/' : ''
  return lead + out.join('/')
}

export type LinkTarget = { kind: 'external'; href: string } | { kind: 'anchor'; id: string } | { kind: 'file'; ref: PathRef } | { kind: 'none' }

// linkTarget reads a link in a Markdown file shown from fromPath. Web and
// mail links stay external, #heading links scroll the document, and other
// links name a file relative to the document, with #L12 or :12 as a line.
// An empty fromPath leaves a relative path as it is, for the session's
// folder to resolve.
export function linkTarget(fromPath: string, href: string | undefined): LinkTarget {
  const h = (href ?? '').trim()
  if (!h) return { kind: 'none' }
  if (/^(https?:|mailto:)/i.test(h)) return { kind: 'external', href: h }
  if (/^[a-z][a-z0-9+.-]*:/i.test(h)) return { kind: 'none' }
  if (h.startsWith('#')) return { kind: 'anchor', id: decodeSafe(h.slice(1)) }
  const [beforeHash = '', hash = ''] = h.split('#', 2)
  const pathPart = decodeSafe(beforeHash.split('?', 1)[0] ?? '')
  if (!pathPart) return { kind: 'none' }
  const suffix = /^(.+?):(\d+)(?::\d+)?$/.exec(pathPart)
  const path = joinPath(dirname(fromPath), suffix?.[1] ?? pathPart)
  const line = /^L(\d+)/.exec(hash)?.[1] ?? suffix?.[2]
  return { kind: 'file', ref: line ? { path, line: Number(line) } : { path } }
}

function decodeSafe(s: string): string {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}

// slug makes a heading id the way GitHub does, so #links inside a
// document find their heading.
export function slug(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s/g, '-')
}

// insideDir reports whether a path named in a session stays in its
// folder: relative paths without .. escapes, or absolute paths under dir.
// Remote devices only get links to these; the server checks again.
export function insideDir(path: string, dir: string | undefined): boolean {
  if (!dir || path.startsWith('~')) return false
  const full = joinPath(dir, path)
  const base = dir.endsWith('/') ? dir : dir + '/'
  return full === dir || full.startsWith(base)
}

export const insideDirNote = "Only files inside the session's folder can be viewed from here."

// oneLinePerRow drops the newlines Shiki puts between its line spans, so
// each line can be its own row with a number and a highlight.
export function oneLinePerRow(html: string): string {
  return html.replace(/<\/span>\n<span class="line"/g, '</span><span class="line"')
}
