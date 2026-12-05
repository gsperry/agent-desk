import { SourcesSettings } from './SourcesSettings'
import { useModal } from './useModal'
import type { ReactNode } from 'react'
import { defaultSnippets, validName, type Snippet } from '../model/snippets'
import { newRule, ruleStatuses, type Rule, type RuleStatus } from '../model/rules'
import type { SummarySettings } from '../model/summaries'
import { darkThemes, lightThemes, type DarkTheme, type LightTheme } from '../model/themes'
import { useRemote } from '../remote-context'
import { RemoteAccess, type RemoteSettings, type RemoteStatus } from './RemoteAccess'
import type { Template } from '../model/templates'
import type { Order } from '../model/sidebar'
import { fontSizes, type EditsOpen, type Open, type Theme, type ViewPrefs, type Width } from '../model/viewprefs'
import { desktopInvoke } from '../notify'
import { desktopDictate } from '../dictate'
import { StartAtLogin } from './StartAtLogin'
import type { SourceStatus, SourcesView, SpeechStatus } from '../types'
import { asTyped } from './asTyped'

interface Props {
  prefs: ViewPrefs
  onChange: (p: ViewPrefs) => void
  snippets: Snippet[]
  onSnippets: (s: Snippet[]) => void
  templates: Template[]
  onTemplates: (t: Template[]) => void
  rules: Rule[]
  onRules: (r: Rule[]) => void
  summaries: SummarySettings
  onSummaries: (s: SummarySettings) => void
  loadRemote: () => Promise<{ data?: RemoteSettings; status?: RemoteStatus; available: boolean; error?: string }>
  saveRemote: (s: RemoteSettings) => Promise<{ data?: RemoteSettings; status?: RemoteStatus; error?: string }>
  onOpenWelcome: () => void
  // speech is read aloud's status on the desk.
  speech: SpeechStatus | null
  // loadSources reads sources.json; sourceStatuses are the live states.
  loadSources: () => Promise<SourcesView | null>
  sourceStatuses: SourceStatus[]
  onClose: () => void
}

function Segmented<T extends string>({
  label,
  value,
  options,
  titles,
  onChange,
}: {
  label: string
  value: T
  options: [T, string][]
  // titles describe options on hover.
  titles?: Partial<Record<T, string>>
  onChange: (v: T) => void
}) {
  return (
    <div className="setting">
      <span className="setting-label">{label}</span>
      <div className="segmented" role="radiogroup" aria-label={label}>
        {options.map(([v, text]) => (
          <button
            key={v}
            type="button"
            role="radio"
            aria-checked={v === value}
            className={v === value ? 'active' : undefined}
            title={titles?.[v]}
            onClick={() => {
              onChange(v)
            }}
          >
            {text}
          </button>
        ))}
      </div>
    </div>
  )
}

const openClosed: [Open, string][] = [
  ['closed', 'Collapsed'],
  ['open', 'Expanded'],
]

export function Settings({ prefs, onChange, snippets, onSnippets, templates, onTemplates, rules, onRules, summaries, onSummaries, loadRemote, saveRemote, onOpenWelcome, speech, loadSources, sourceStatuses, onClose }: Props) {
  const panel = useModal<HTMLDivElement>()
  const onDesk = !useRemote().remote
  // The desktop app's own settings, present only inside it.
  const desktop = onDesk ? desktopInvoke() : undefined
  const setRule = (id: string, p: Partial<Rule>) => {
    onRules(rules.map((r) => (r.id === id ? { ...r, ...p } : r)))
  }
  const set = (p: Partial<ViewPrefs>) => {
    onChange({ ...prefs, ...p })
  }
  const collapse = (p: Partial<ViewPrefs['collapse']>) => {
    onChange({ ...prefs, collapse: { ...prefs.collapse, ...p } })
  }
  return (
    <div className="overlay" onMouseDown={onClose}>
      <div
        ref={panel}
        className="settings"
        role="dialog"
        aria-modal="true"
        aria-label="Settings"
        onMouseDown={(e) => {
          e.stopPropagation()
        }}
        onKeyDown={(e) => {
          if (e.key === 'Escape') onClose()
        }}
      >
        <header className="settings-head">
          <h2>Settings</h2>
          <button type="button" className="link-button" onClick={onClose} autoFocus>
            Done
          </button>
        </header>
        <Section title="Appearance">
          <Segmented<Theme>
            label="Theme"
            value={prefs.theme}
            options={[
              ['system', 'System'],
              ['light', 'Light'],
              ['dark', 'Dark'],
            ]}
            onChange={(theme) => {
              set({ theme })
            }}
          />
          <Segmented<LightTheme>
            label="Light theme"
            value={prefs.lightTheme}
            options={lightThemes.map((t) => [t.id, t.name])}
            titles={Object.fromEntries(lightThemes.map((t) => [t.id, t.note]))}
            onChange={(lightTheme) => {
              set({ lightTheme })
            }}
          />
          <Segmented<DarkTheme>
            label="Dark theme"
            value={prefs.darkTheme}
            options={darkThemes.map((t) => [t.id, t.name])}
            titles={Object.fromEntries(darkThemes.map((t) => [t.id, t.note]))}
            onChange={(darkTheme) => {
              set({ darkTheme })
            }}
          />
          <div className="setting">
            <span className="setting-label">Font size</span>
            <div className="stepper">
              <button
                type="button"
                aria-label="Smaller text"
                disabled={prefs.fontSize <= fontSizes.min}
                onClick={() => {
                  set({ fontSize: prefs.fontSize - 1 })
                }}
              >
                A−
              </button>
              <span aria-live="polite">{prefs.fontSize}px</span>
              <button
                type="button"
                aria-label="Larger text"
                disabled={prefs.fontSize >= fontSizes.max}
                onClick={() => {
                  set({ fontSize: prefs.fontSize + 1 })
                }}
              >
                A+
              </button>
            </div>
          </div>
          <Segmented<Width>
            label="Reading width"
            value={prefs.width}
            options={[
              ['narrow', 'Narrow'],
              ['medium', 'Medium'],
              ['wide', 'Wide'],
              ['full', 'Full'],
            ]}
            onChange={(width) => {
              set({ width })
            }}
          />
          <Segmented<Order>
            label="Session order"
            value={prefs.order}
            options={[
              ['manager', "Agent-manager's"],
              ['attention', 'Needs you first'],
            ]}
            onChange={(order) => {
              set({ order })
            }}
          />
          <p className="muted setting-note">
            Agent-manager's order is the one you set there with its reorder keys. It stays put when a status changes, and a session that needs you shows by its bold name and the Needs you filter. Needs you first moves sessions and groups as statuses change.
          </p>
          <div className="setting">
            <label className="check">
              <input
                type="checkbox"
                checked={prefs.stats}
                onChange={(e) => {
                  set({ stats: e.target.checked })
                }}
              />{' '}
              Show system stats in the sidebar
            </label>
            <p className="muted setting-note">CPU load, memory, swap and free disk space. Alerts for a nearly full disk or running out of memory follow the notification setting.</p>
          </div>
        </Section>
        {onDesk && (
          <Section title="Setup">
            <div className="setting">
              <span className="setting-label">Programs, manager, CLIs and importing conversations</span>
              <button type="button" className="secondary" onClick={onOpenWelcome}>
                Setup checklist
              </button>
            </div>
          </Section>
        )}
        {onDesk && (
          <Section title="Sources">
            <SourcesSettings load={loadSources} statuses={sourceStatuses} />
          </Section>
        )}
        {desktop && (
          <Section title="Desktop app">
            <StartAtLogin invoke={desktop} />
          </Section>
        )}
        <Section title="Start collapsed or expanded">
          <Segmented<EditsOpen>
            label="Edits and writes"
            value={prefs.collapse.edits}
            options={[
              ['closed', 'Collapsed'],
              ['auto', 'Small diffs'],
              ['open', 'Expanded'],
            ]}
            onChange={(edits) => {
              collapse({ edits })
            }}
          />
          <Segmented<Open>
            label="Shell commands"
            value={prefs.collapse.bash}
            options={openClosed}
            onChange={(bash) => {
              collapse({ bash })
            }}
          />
          <Segmented<Open>
            label="Reads and searches"
            value={prefs.collapse.read}
            options={openClosed}
            onChange={(read) => {
              collapse({ read })
            }}
          />
          <Segmented<Open>
            label="Subagents"
            value={prefs.collapse.agents}
            options={openClosed}
            onChange={(agents) => {
              collapse({ agents })
            }}
          />
          <Segmented<Open>
            label="Other tools"
            value={prefs.collapse.other}
            options={openClosed}
            onChange={(other) => {
              collapse({ other })
            }}
          />
          <Segmented<Open>
            label="Thinking"
            value={prefs.collapse.thinking}
            options={openClosed}
            onChange={(thinking) => {
              collapse({ thinking })
            }}
          />
          <p className="muted setting-note">Failed tool calls always start expanded. Changes apply to blocks as they appear.</p>
        </Section>
        {onDesk && (
          <>
        <Section title="Reply snippets">
          <p className="muted setting-note">
            Insert from the composer's ⋯ menu, or type /name and press Tab. {'{session}'}, {'{branch}'}, {'{project}'} and {'{directory}'} are filled in.
          </p>
          {snippets.map((sn, i) => (
            <div key={i} className="snippet-edit">
              <input
                {...asTyped}
                aria-label="Snippet name"
                value={sn.name}
                className={validName(sn.name) ? undefined : 'invalid'}
                onChange={(e) => {
                  onSnippets(snippets.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))
                }}
              />
              <textarea
                {...asTyped}
                aria-label="Snippet text"
                rows={2}
                value={sn.text}
                onChange={(e) => {
                  onSnippets(snippets.map((x, j) => (j === i ? { ...x, text: e.target.value } : x)))
                }}
              />
              <button
                type="button"
                className="link-button"
                onClick={() => {
                  onSnippets(snippets.filter((_, j) => j !== i))
                }}
              >
                Remove
              </button>
            </div>
          ))}
          <div className="snippet-actions">
            <button
              type="button"
              className="link-button"
              onClick={() => {
                onSnippets([...snippets, { name: `snippet${String(snippets.length + 1)}`, text: '' }])
              }}
            >
              Add snippet
            </button>
            <button
              type="button"
              className="link-button"
              onClick={() => {
                onSnippets(defaultSnippets)
              }}
            >
              Restore defaults
            </button>
          </div>
        </Section>
        <Section title="Rules">
          <p className="muted setting-note">
            When a session reaches a status, notify you, suggest a reply, or both. A suggested reply shows above the composer and is only sent when you press Send. Rules run while an Agent Desk tab is open.
          </p>
          {rules.map((r) => (
            <fieldset key={r.id} className="rule-edit" aria-label={`Rule ${r.name}`}>
              <div className="rule-line">
                <input
                  type="checkbox"
                  aria-label="Enabled"
                  checked={r.enabled}
                  onChange={(e) => {
                    setRule(r.id, { enabled: e.target.checked })
                  }}
                />
                <input
                  {...asTyped}
                  aria-label="Rule name"
                  value={r.name}
                  onChange={(e) => {
                    setRule(r.id, { name: e.target.value })
                  }}
                />
                <button
                  type="button"
                  className="link-button"
                  aria-label={`Remove rule ${r.name}`}
                  onClick={() => {
                    onRules(rules.filter((x) => x.id !== r.id))
                  }}
                >
                  Remove
                </button>
              </div>
              <div className="rule-line">
                <span className="muted">When a session matching</span>
                <input
                  {...asTyped}
                  aria-label="Match"
                  placeholder="any session"
                  value={r.match}
                  onChange={(e) => {
                    setRule(r.id, { match: e.target.value })
                  }}
                />
                <select
                  aria-label="Status"
                  value={r.status}
                  onChange={(e) => {
                    setRule(r.id, { status: e.target.value as RuleStatus })
                  }}
                >
                  {ruleStatuses.map(([v, label]) => (
                    <option key={v} value={v}>
                      {label}
                    </option>
                  ))}
                </select>
              </div>
              <label className="check">
                <input
                  type="checkbox"
                  checked={r.notify}
                  onChange={(e) => {
                    setRule(r.id, { notify: e.target.checked })
                  }}
                />{' '}
                Notify me
              </label>
              <textarea
                {...asTyped}
                aria-label="Suggested reply"
                rows={2}
                placeholder="Suggested reply (optional). {session}, {branch}, {project} and {directory} are filled in."
                value={r.prompt}
                onChange={(e) => {
                  setRule(r.id, { prompt: e.target.value })
                }}
              />
            </fieldset>
          ))}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              onRules([...rules, newRule(`r${String(Date.now())}`)])
            }}
          >
            Add rule
          </button>
        </Section>
        {desktopDictate() !== null && (
          <Section title="Voice input">
            <label className="check">
              <input
                type="checkbox"
                checked={prefs.dictation}
                onChange={(e) => {
                  set({ dictation: e.target.checked })
                }}
              />{' '}
              Show the mic button in reply boxes
            </label>
            <p className="muted setting-note">
              Press the mic, speak, and press it again; the words appear in the box for you to check and send. Speech is turned into text on this Mac with Apple's on-device recognition, so no audio leaves it. macOS asks for microphone and speech recognition access the first time. If on-device dictation is missing for your language, add it in System Settings › Keyboard › Dictation.
            </p>
          </Section>
        )}
        <Section title="Read aloud">
            {speech?.available ? (
              <p className="muted setting-note">
                Replies have a 🔊 button that reads them with {speech.provider === 'elevenlabs' ? 'ElevenLabs' : speech.provider}
                {speech.voice ? ` (voice ${speech.voice})` : ''}. Each press sends that reply's text, without its code, to the service, and uses your credits. Nothing is read on its own.
              </p>
            ) : (
              <>
                <p className="muted setting-note">
                  Off. To read replies aloud with ElevenLabs, put your API key in <code>tts.json</code> in Agent Desk's config folder (<code>~/Library/Application Support/agent-desk/</code> on macOS, <code>~/.config/agent-desk/</code> on Linux), readable only by you:
                </p>
                <pre className="setting-code">{'{"provider": "elevenlabs", "apiKey": "…", "voiceId": "…"}'}</pre>
                <p className="muted setting-note">
                  Then <code>chmod 600</code> it and reopen Settings. Agent Desk never asks for the key here and never sends it to this page. Each press of 🔊 sends one reply's text, without code, to ElevenLabs and uses your credits.
                </p>
                {speech?.problem && <p className="form-error">{speech.problem}</p>}
              </>
            )}
          </Section>
        <Section title="Catch-up summaries">
          <p className="muted setting-note">
            Adds a “Catch me up” button to sessions. It runs your own Claude Code CLI (<code>claude -p</code>) on what happened since you last looked, with no tools.{' '}
            <strong>Each summary costs tokens on your Claude Code provider.</strong> Nothing runs until you press the button.
          </p>
          <label className="check">
            <input
              type="checkbox"
              checked={summaries.enabled}
              onChange={(e) => {
                onSummaries({ ...summaries, enabled: e.target.checked })
              }}
            />{' '}
            Allow catch-up summaries
          </label>
          <label className="field summary-model">
            <span>Model</span>
            <input
              {...asTyped}
              value={summaries.model}
              placeholder="haiku"
              onChange={(e) => {
                onSummaries({ ...summaries, model: e.target.value })
              }}
            />
          </label>
        </Section>
        <Section title="Session templates">
          <p className="muted setting-note">Save one from the new session form with “Save as template”; pick it at the top of the form next time.</p>
          {templates.length === 0 && <p className="muted setting-note">No templates yet.</p>}
          <ul className="template-list">
            {templates.map((t) => (
              <li key={t.name}>
                <strong>{t.name}</strong>
                <span className="muted">{templateSummary(t)}</span>
                <button
                  type="button"
                  className="link-button"
                  aria-label={`Remove template ${t.name}`}
                  onClick={() => {
                    onTemplates(templates.filter((x) => x.name !== t.name))
                  }}
                >
                  Remove
                </button>
              </li>
            ))}
          </ul>
        </Section>
            <Section title="Remote access">
              <RemoteAccess load={loadRemote} save={saveRemote} speech={speech?.available ? (speech.provider === 'elevenlabs' ? 'ElevenLabs' : speech.provider) : undefined} />
            </Section>
          </>
        )}
      </div>
    </div>
  )
}

function templateSummary(t: Template): string {
  return [t.tool, t.directory, t.group && `group ${t.group}`, t.worktree && 'worktree', t.model, t.effort, t.prompt && 'with prompt'].filter(Boolean).join(' · ')
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="settings-section">
      <h3>{title}</h3>
      {children}
    </section>
  )
}
