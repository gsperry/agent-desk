import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { highlightLimit, insideDirNote, isHtml, isMarkdown, linkTarget, oneLinePerRow, opensInBrowser } from '../model/fileview'
import type { PathRef } from '../model/paths'
import { relativePath } from '../model/transcript'
import { DocumentMarkdown, headingIdPrefix } from '../render/Markdown'
import { highlight, langForPath } from '../render/highlight'
import { wantsEditor, type OpenApp } from '../session-context'
import type { FileText } from '../types'

interface Props {
  sessionId: string
  target: PathRef
  // dir is the session's folder, for showing paths relative to it.
  dir?: string
  read: (sessionId: string, path: string, known?: string) => Promise<{ file?: FileText; error?: string; reason?: string }>
  // openOutside is set on the desk, where VS Code or the browser can open
  // the file.
  openOutside?: (ref: PathRef, app: OpenApp) => void
  accepts: (ref: PathRef) => boolean
  onClose: () => void
}

// The viewer checks the file for changes this often.
const refreshMs = 2000

interface Shown {
  path: string
  version: string
  text: string
}

// FileView shows a text file over the conversation: Markdown formatted or
// as source, other files as numbered, colored lines. It follows links
// between files, keeps up with edits, and closes with Esc.
export function FileView({ sessionId, target, dir, read, openOutside, accepts, onClose }: Props) {
  const [stack, setStack] = useState<PathRef[]>([target])
  const current = stack[stack.length - 1] ?? target
  // loaded is what the last read returned, for the stack entry in key; a
  // different key means the current file is still loading.
  const [loaded, setLoaded] = useState<{ key: string; file?: Shown; failure?: { message: string; reason?: string } } | null>(null)
  const key = `${String(stack.length)}:${current.path}`
  const file = loaded?.key === key ? (loaded.file ?? null) : null
  const failure = loaded?.key === key ? (loaded.failure ?? null) : null
  const [note, setNote] = useState<string | null>(null)
  const markdown = isMarkdown(current.path)
  const [mode, setMode] = useState<'formatted' | 'source'>(current.line ? 'source' : 'formatted')
  const box = useRef<HTMLElement>(null)

  useEffect(() => {
    box.current?.focus()
  }, [])

  // Load the current file, then poll for changes while it is shown.
  useEffect(() => {
    let live = true
    let version = ''
    let timer: ReturnType<typeof setTimeout> | undefined
    const load = async () => {
      const r = await read(sessionId, current.path, version || undefined)
      if (!live) return
      if (r.file) {
        if (!r.file.unchanged) {
          version = r.file.version
          setLoaded({ key, file: { path: r.file.path, version: r.file.version, text: r.file.text ?? '' } })
        }
      } else if (!version) {
        setLoaded({ key, failure: { message: r.error ?? 'Could not read the file.', reason: r.reason } })
      }
      timer = setTimeout(() => void load(), refreshMs)
    }
    void load()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [sessionId, current.path, key, read])

  const go = useCallback((ref: PathRef) => {
    setNote(null)
    setMode(ref.line || !isMarkdown(ref.path) ? 'source' : 'formatted')
    setStack((s) => [...s, ref])
  }, [])

  const onLink = useCallback(
    (href: string | undefined, e: React.MouseEvent<HTMLAnchorElement>) => {
      // Links resolve against the path as it was asked for, so a relative
      // path stays relative to the session's folder.
      const t = linkTarget(current.path, href)
      if (t.kind === 'external') window.open(t.href, '_blank', 'noopener,noreferrer')
      else if (t.kind === 'anchor') document.getElementById(headingIdPrefix + t.id)?.scrollIntoView({ block: 'start' })
      else if (t.kind === 'file') {
        if (openOutside && wantsEditor(e)) openOutside(t.ref, 'editor')
        else if (openOutside && opensInBrowser(t.ref)) openOutside(t.ref, 'browser')
        else if (accepts(t.ref)) go(t.ref)
        else setNote(insideDirNote)
      }
    },
    [current.path, openOutside, accepts, go],
  )

  const shown = file?.path ?? current.path
  const label = relativePath(shown, dir)
  return (
    <section
      className="file-view"
      aria-label={`File ${label}`}
      tabIndex={-1}
      ref={box}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.stopPropagation()
          onClose()
        }
      }}
    >
      <header className="file-head">
        {stack.length > 1 && (
          <button
            type="button"
            className="link-button"
            title="Back to the previous file"
            onClick={() => {
              setNote(null)
              const prev = stack[stack.length - 2]
              if (prev) setMode(prev.line || !isMarkdown(prev.path) ? 'source' : 'formatted')
              setStack((s) => s.slice(0, -1))
            }}
          >
            ‹ Back
          </button>
        )}
        <span className="file-path" title={shown}>
          {label}
          {current.line ? <span className="muted">:{current.line}</span> : null}
        </span>
        {markdown && (
          <div className="segmented" role="radiogroup" aria-label="Show">
            {(['formatted', 'source'] as const).map((m) => (
              <button
                key={m}
                type="button"
                role="radio"
                aria-checked={mode === m}
                className={mode === m ? 'active' : undefined}
                onClick={() => {
                  setMode(m)
                }}
              >
                {m === 'formatted' ? 'Formatted' : 'Source'}
              </button>
            ))}
          </div>
        )}
        {openOutside && isHtml(shown) && (
          <button
            type="button"
            className="link-button"
            onClick={() => {
              openOutside({ path: shown }, 'browser')
            }}
          >
            Open in browser
          </button>
        )}
        {openOutside && (
          <button
            type="button"
            className="link-button"
            onClick={() => {
              openOutside({ path: shown, line: current.line }, 'editor')
            }}
          >
            Open in VS Code
          </button>
        )}
        <button type="button" className="file-close" aria-label="Close the file" title="Close (Esc)" onClick={onClose}>
          ×
        </button>
      </header>
      {note && <p className="file-note">{note}</p>}
      <div className="file-body">
        {failure ? (
          <div className="file-failure">
            <p>{failure.message}</p>
            {openOutside && (failure.reason === 'too_large' || failure.reason === 'binary') && (
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  openOutside(current, 'editor')
                }}
              >
                Open in VS Code
              </button>
            )}
          </div>
        ) : !file ? (
          <p className="muted file-loading">Reading the file…</p>
        ) : markdown && mode === 'formatted' ? (
          <div className="file-doc">
            <DocumentMarkdown text={file.text} onLink={onLink} />
          </div>
        ) : (
          <SourceLines key={file.path} text={file.text} path={file.path} line={current.line} />
        )}
      </div>
    </section>
  )
}

// SourceLines shows a file as numbered lines, colored when its language
// is known and it is not too large, with the linked line marked and
// scrolled into view once.
function SourceLines({ text, path, line }: { text: string; path: string; line?: number }) {
  const lang = text.length <= highlightLimit ? langForPath(path) : null
  const [html, setHtml] = useState<{ text: string; html: string } | null>(null)
  const code = useRef<HTMLDivElement>(null)
  const scrolled = useRef(false)

  useEffect(() => {
    if (!lang) return
    let live = true
    // A final newline ends the last line; it does not start another.
    highlight(text.endsWith('\n') ? text.slice(0, -1) : text, lang)
      .then((h) => {
        if (live) setHtml({ text, html: oneLinePerRow(h) })
      })
      .catch(() => undefined)
    return () => {
      live = false
    }
  }, [text, lang])

  const colored = html !== null && html.text === text
  useLayoutEffect(() => {
    if (!line || !code.current) return
    const rows = code.current.querySelectorAll('.line')
    rows.forEach((r) => {
      r.classList.remove('target')
    })
    const row = rows[line - 1]
    if (!row) return
    row.classList.add('target')
    if (!scrolled.current) {
      scrolled.current = true
      row.scrollIntoView({ block: 'center' })
    }
  }, [line, colored, text])

  if (colored) {
    // Shiki escapes the code it highlights.
    return <div className="file-code" ref={code} dangerouslySetInnerHTML={{ __html: html.html }} />
  }
  const lines = text.endsWith('\n') ? text.slice(0, -1).split('\n') : text.split('\n')
  return (
    <div className="file-code" ref={code}>
      <pre className="shiki plain">
        <code>
          {lines.map((l, i) => (
            <span key={i} className="line">
              {l}
            </span>
          ))}
        </code>
      </pre>
    </div>
  )
}
