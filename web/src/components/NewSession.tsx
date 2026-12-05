import { useEffect, useRef, useState } from 'react'
import { directoryChoices, formProblem, listedFolder } from '../model/spawn'
import { applyTemplate, templateFrom, type Template } from '../model/templates'
import type { SessionView, SpawnOptions, SpawnRequest } from '../types'
import { Dialog } from './Dialog'
import { enterAction, insertNewline, isTouch, nativeNewline } from '../model/compose'
import { asTyped } from './asTyped'

interface Props {
  initial: SpawnRequest
  // directories are folders sessions use, by source ('' is this Mac).
  directories: Record<string, string[]>
  // sources are where a session can start: '' for this Mac, then the
  // sources that are answering.
  sources: string[]
  loadOptions: (source?: string) => Promise<{ data?: SpawnOptions; error?: string }>
  spawn: (r: SpawnRequest) => Promise<{ data?: SessionView; error?: string }>
  onStarted: (id: string) => void
  onClose: () => void
  // resumeTitle names the conversation being resumed.
  resumeTitle?: string
  templates: Template[]
  onSaveTemplate: (t: Template) => void
  // listDirs lists the folders in a directory under home; absent on a
  // remote device, which gets only the folders sessions use.
  listDirs?: (path: string) => Promise<string[]>
}

// listDelay waits for typing to pause before a folder is listed.
const listDelay = 150

export function NewSession({ initial, directories: allDirectories, sources, loadOptions, spawn, onStarted, onClose, resumeTitle, templates, onSaveTemplate, listDirs: listLocal }: Props) {
  // Most sessions start under the home folder, so an empty directory
  // starts as ~/.
  const [form, setForm] = useState<SpawnRequest>(() => (initial.directory || initial.resume ? initial : { ...initial, directory: '~/' }))
  const [listing, setListing] = useState<{ folder: string; dirs: string[] } | null>(null)
  // When the form opens at ~/, the directory has the focus with the cursor
  // after it, ready for the rest of the path. Later focus behaves as usual,
  // so tabbing in still selects the whole path.
  const directoryBox = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const box = directoryBox.current
    if (!box || box.readOnly || box.value !== '~/') return
    box.focus()
    box.setSelectionRange(box.value.length, box.value.length)
  }, [])
  const [options, setOptions] = useState<SpawnOptions | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [advanced, setAdvanced] = useState(false)
  const [templateName, setTemplateName] = useState<string | null>(null)
  const [savedAs, setSavedAs] = useState<string | null>(null)

  // Each source has its own CLIs and groups, read when it is chosen.
  const source = form.source ?? ''
  useEffect(() => {
    let live = true
    void loadOptions(source || undefined).then((r) => {
      if (!live) return
      if (r.data) {
        const o = r.data
        setOptions(o)
        setError(null)
        setForm((f) => (f.resume ? f : { ...f, tool: f.tool && o.tools.includes(f.tool) ? f.tool : o.defaultTool, worktree: f.worktree || o.worktreeDefault }))
      } else setError(r.error ?? 'Could not read agent-manager settings.')
    })
    return () => {
      live = false
    }
  }, [loadOptions, source])
  // A source's folders are not on this Mac, so only this Mac's are listed.
  const listDirs = source ? undefined : listLocal
  const directories = allDirectories[source] ?? []

  // The folder being typed is listed, so its subfolders are offered.
  const folder = listedFolder(form.directory)
  useEffect(() => {
    if (!listDirs || folder === null || listing?.folder === folder) return
    let live = true
    const t = setTimeout(() => {
      void listDirs(folder).then((dirs) => {
        if (live) setListing({ folder, dirs })
      })
    }, listDelay)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [listDirs, folder, listing?.folder])
  const choices = directoryChoices(directories, listDirs && listing?.folder === folder ? folder : null, listing?.dirs ?? [], options?.home)

  const set = (p: Partial<SpawnRequest>) => {
    setForm((f) => ({ ...f, ...p }))
  }
  const problem = formProblem(form)
  const resuming = Boolean(form.resume)

  const submit = () => {
    if (problem || busy) return
    setBusy(true)
    setError(null)
    void spawn(form).then((r) => {
      setBusy(false)
      if (r.data) onStarted(r.data.id)
      else setError(r.error ?? 'The session did not start.')
    })
  }

  return (
    <Dialog
      title={resuming ? 'Resume conversation' : 'New session'}
      onClose={busy ? () => undefined : onClose}
      footer={
        <>
          {!resuming && !busy && templateName === null && (
            <button
              type="button"
              className="link-button template-save"
              onClick={() => {
                setTemplateName('')
                setSavedAs(null)
              }}
            >
              {savedAs ? `Saved “${savedAs}”` : 'Save as template'}
            </button>
          )}
          {templateName !== null && (
            <span className="template-name">
              <input
                {...asTyped}
                aria-label="Template name"
                placeholder="Template name"
                value={templateName}
                autoFocus
                onChange={(e) => {
                  setTemplateName(e.target.value)
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') {
                    e.stopPropagation()
                    setTemplateName(null)
                  }
                }}
              />
              <button
                type="button"
                className="secondary"
                disabled={templateName.trim() === ''}
                onClick={() => {
                  onSaveTemplate(templateFrom(templateName, form))
                  setSavedAs(templateName.trim())
                  setTemplateName(null)
                }}
              >
                Save
              </button>
            </span>
          )}
          {busy && <span className="muted dialog-note">Starting. The first launch of a CLI can take up to two minutes.</span>}
          <button type="button" className="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="button" className="send" onClick={submit} disabled={busy || problem !== null || !options}>
            {busy ? 'Starting…' : resuming ? 'Resume' : 'Start'}
          </button>
        </>
      }
    >
      <form
        className="form"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        {!resuming && templates.length > 0 && (
          <label className="field">
            <span>Template</span>
            <select
              defaultValue=""
              onChange={(e) => {
                const t = templates.find((x) => x.name === e.target.value)
                if (t) {
                  setForm((f) => applyTemplate(f, t))
                  if (t.model || t.effort) setAdvanced(true)
                }
              }}
            >
              <option value="">None</option>
              {templates.map((t) => (
                <option key={t.name} value={t.name}>
                  {t.name}
                </option>
              ))}
            </select>
          </label>
        )}
        {resuming && (
          <p className="muted resume-note">
            Reopens “{resumeTitle ?? form.resume}” as a new agent-manager session, in the directory it was saved in.
          </p>
        )}
        {!resuming && sources.length > 1 && (
          <label className="field">
            <span>Runs on</span>
            <select
              aria-label="Runs on"
              value={source}
              onChange={(e) => {
                const next = e.target.value
                setOptions(null)
                // Groups belong to a source, and ~/ means this Mac.
                setForm((f) => ({ ...f, source: next || undefined, group: '', directory: next ? (f.directory.startsWith('~') ? '' : f.directory) : f.directory || '~/' }))
              }}
            >
              {sources.map((s) => (
                <option key={s} value={s}>
                  {s || 'This Mac'}
                </option>
              ))}
            </select>
          </label>
        )}
        <label className="field">
          <span>Directory</span>
          <input
            {...asTyped}
            list="directories"
            readOnly={resuming && Boolean(initial.directory)}
            value={form.directory}
            placeholder={source ? `/path/inside/${source}` : '/path/to/project'}
            ref={directoryBox}
            autoFocus={!form.directory}
            onChange={(e) => {
              set({ directory: e.target.value })
            }}
          />
          <datalist id="directories">
            {choices.map((d) => (
              <option key={d} value={d} />
            ))}
          </datalist>
        </label>
        <label className="field">
          <span>Name</span>
          <input
            {...asTyped}
            value={form.name}
            placeholder="Left empty, the agent names it"
            autoFocus={Boolean(form.directory) && form.directory !== '~/'}
            onChange={(e) => {
              set({ name: e.target.value })
            }}
          />
        </label>
        <div className="field-row">
          {!resuming && (
          <label className="field">
            <span>CLI</span>
            <select
              value={form.tool}
              onChange={(e) => {
                set({ tool: e.target.value })
              }}
            >
              {(options?.tools ?? [form.tool]).map((t) => (
                <option key={t} value={t}>
                  {t}
                </option>
              ))}
            </select>
          </label>
          )}
          <label className="field">
            <span>Group</span>
            <select
              value={form.group}
              onChange={(e) => {
                set({ group: e.target.value })
              }}
            >
              <option value="">None</option>
              {(options?.groups ?? []).map((g) => (
                <option key={g.path} value={g.path}>
                  {g.path}
                </option>
              ))}
            </select>
          </label>
        </div>
        {!resuming && (
        <label className="check">
          <input
            type="checkbox"
            checked={form.worktree}
            onChange={(e) => {
              set({ worktree: e.target.checked })
            }}
          />{' '}
          Own git worktree and branch
        </label>
        )}
        <label className="field">
          <span>First prompt</span>
          <textarea
            {...asTyped}
            rows={4}
            value={form.prompt}
            placeholder={resuming ? 'Optional. Sent once the conversation reopens.' : 'Optional. The agent starts on it right away.'}
            onChange={(e) => {
              set({ prompt: e.target.value })
            }}
            onKeyDown={(e) => {
              const touch = isTouch()
              const enter = enterAction(e.nativeEvent, touch)
              if (enter === 'send') {
                e.preventDefault()
                submit()
              } else if (enter === 'newline' && !nativeNewline(e.nativeEvent, touch)) {
                e.preventDefault()
                insertNewline(e.currentTarget)
              }
            }}
          />
        </label>
        <button
          type="button"
          className="link-button"
          onClick={() => {
            setAdvanced(!advanced)
          }}
        >
          {advanced ? '▾' : '▸'} Model and effort
        </button>
        {advanced && (
          <div className="field-row">
            <label className="field">
              <span>Model</span>
              <input
                {...asTyped}
                value={form.model}
                placeholder="CLI default"
                onChange={(e) => {
                  set({ model: e.target.value })
                }}
              />
            </label>
            <label className="field">
              <span>Effort</span>
              <input
                {...asTyped}
                value={form.effort}
                placeholder="CLI default"
                onChange={(e) => {
                  set({ effort: e.target.value })
                }}
              />
            </label>
          </div>
        )}
        <button type="submit" hidden />
      </form>
      {problem && form.directory && <p className="form-error">{problem}</p>}
      {error && <p className="form-error">{error}</p>}
    </Dialog>
  )
}
