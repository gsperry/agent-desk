import { useEffect, useState } from 'react'
import type { SourceStatus, SourcesView } from '../types'

interface Props {
  load: () => Promise<SourcesView | null>
  // statuses are the live states from the session list.
  statuses: SourceStatus[]
}

// SourcesSettings shows sources.json read-only: a source's prefix is a
// command Agent Desk runs, so it changes only in the file, which Agent Desk
// reloads on its own. It also shows the folder pasted images go to, which
// a container mounts read-only at the same path to read them.
export function SourcesSettings({ load, statuses }: Props) {
  const [view, setView] = useState<SourcesView | null | undefined>(undefined)
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    let live = true
    void load().then((v) => {
      if (live) setView(v)
    })
    return () => {
      live = false
    }
  }, [load])

  if (view === undefined) return <p className="muted">Reading sources…</p>
  if (view === null) return <p className="muted">Could not read the sources.</p>
  const state = (name: string) => statuses.find((s) => s.name === name)
  return (
    <div className="sources-settings">
      <p className="muted setting-note">
        Sessions on this Mac always show. Other agent-managers, such as one in a container, are listed in <code>{view.path}</code>, readable only by you. Agent Desk reloads it when it
        changes.
      </p>
      {view.error && <p className="form-error">{view.error}</p>}
      <ul className="source-list" aria-label="Sources">
        <li>
          <strong>local</strong> <span className="muted">this Mac</span>
        </li>
        {view.config.sources.map((s) => {
          const st = state(s.name)
          return (
            <li key={s.name}>
              <strong>{s.name}</strong>{' '}
              <span className={`chip source-state source-${st?.state ?? 'connecting'}`}>{st?.state ?? 'connecting'}</span>
              {st?.error && <span className="muted"> {st.error}</span>}
              <div className="source-detail">
                <span className="muted">Prefix</span> <code>{JSON.stringify(s.prefix)}</code>
              </div>
              <div className="source-detail">
                <span className="muted">Transcripts</span> <code>{s.projects}</code>
              </div>
            </li>
          )
        })}
      </ul>
      <div className="setting">
        <span className="setting-label">Pasted images</span>
        <code className="paste-dir">{view.pasteDir}</code>
        <button
          type="button"
          className="secondary"
          onClick={() => {
            void navigator.clipboard.writeText(view.pasteDir).then(() => {
              setCopied(true)
              setTimeout(() => {
                setCopied(false)
              }, 1200)
            })
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      <p className="muted setting-note">
        A container reads a pasted image only if this folder is mounted into it read-only at the same path. Set <code>pasteDir</code> in sources.json to choose another folder.
      </p>
    </div>
  )
}
