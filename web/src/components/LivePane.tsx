import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { Answer, Screen } from '../types'
import { StyledTerminal } from './StyledTerminal'
import { asTyped } from './asTyped'
import { KeyQueue } from '../model/keyqueue'
import { panelButtons } from '../model/panel'
import { can, useRemote } from '../remote-context'

interface Props {
  sessionId: string
  read: (id: string) => Promise<{ screen?: Screen; message?: string }>
  answer: (id: string, a: Answer) => Promise<string | null>
  readStyled: (id: string) => Promise<{ screen?: string; message?: string }>
  onClose?: () => void
  // screenOn shows the raw screen in a pane opened by a question; the
  // session view holds it so its Terminal button can toggle it too.
  screenOn: boolean
  onScreenOn: (on: boolean) => void
  // typeKeys sends what is typed in the interactive terminal; absent on a
  // remote device, which gets no Interactive switch.
  typeKeys?: (id: string, data: string, opts: { paste: boolean; shell: boolean }) => Promise<{ error?: string; reason?: string }>
}

const colorKey = 'agent-desk:terminal-color'

// The live pane refreshes this often while open.
const refreshMs = 1000

// LivePane shows the agent's terminal screen and answers dialogs on it. It
// is the one place Agent Desk shows terminal text. Without onClose it was
// opened by a waiting session, and the screen itself can be hidden.
export function LivePane({ sessionId, read, answer, readStyled, onClose, screenOn, onScreenOn, typeKeys }: Props) {
  const [color, setColor] = useState(() => localStorage.getItem(colorKey) === 'on')
  const [screen, setScreen] = useState<Screen | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  // typing is the text option being answered, and its draft.
  const [typing, setTyping] = useState<{ index: number; label: string; text: string } | null>(null)
  const [tick, setTick] = useState(0)
  const pre = useRef<HTMLPreElement>(null)
  const answerBox = useRef<HTMLTextAreaElement>(null)
  // interactive sends what is typed in the terminal to the session. It is
  // off each time the pane opens; shellOk is the user's go-ahead to type
  // into a pane whose agent has exited; typeNote says why keys stopped.
  const [interactive, setInteractive] = useState(false)
  const [shellOk, setShellOk] = useState(false)
  const [typeNote, setTypeNote] = useState<{ text: string; shell: boolean } | null>(null)
  const queue = useRef<KeyQueue | null>(null)
  const shellRef = useRef(false)
  useEffect(() => {
    shellRef.current = shellOk
  }, [shellOk])
  useEffect(() => {
    if (!interactive || !typeKeys) return
    const q = new KeyQueue(async (data) => {
      const r = await typeKeys(sessionId, data, { paste: false, shell: shellRef.current })
      if (r.error) {
        q.drop()
        setTypeNote({ text: r.error, shell: r.reason === 'exited_shell' })
      } else setTypeNote(null)
    })
    queue.current = q
    return () => {
      q.drop()
      queue.current = null
    }
  }, [interactive, typeKeys, sessionId])
  const onKeys = useCallback(
    (data: string, paste: boolean) => {
      if (!typeKeys) return
      if (!paste) {
        queue.current?.push(data)
        return
      }
      void queue.current?.flush().then(async () => {
        const r = await typeKeys(sessionId, data, { paste: true, shell: shellRef.current })
        setTypeNote(r.error ? { text: r.error, shell: r.reason === 'exited_shell' } : null)
      })
    },
    [typeKeys, sessionId],
  )

  useEffect(() => {
    let live = true
    void read(sessionId).then((r) => {
      if (!live) return
      // A read that failed keeps no buttons from a screen that may be gone.
      setScreen(r.screen ?? null)
      setMessage(r.message ?? null)
    })
    const t = setTimeout(() => {
      setTick((n) => n + 1)
    }, refreshMs)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [sessionId, read, tick])

  useLayoutEffect(() => {
    if (pre.current) pre.current.scrollTop = pre.current.scrollHeight
  }, [screen?.text])

  // The answer box grows with its text.
  const answerText = typing?.text
  useLayoutEffect(() => {
    const box = answerBox.current
    if (!box) return
    box.style.height = 'auto'
    box.style.height = `${String(box.scrollHeight)}px`
  }, [answerText])

  // send answers, then reads the screen again before the buttons come back,
  // so a second click cannot land on the next prompt through the old ones.
  const send = (a: Answer) => {
    setBusy(true)
    const fingerprint = a.action === 'panel' ? screen?.panel?.fingerprint : screen?.dialog?.fingerprint
    void answer(sessionId, { ...a, fingerprint }).then(async (err) => {
      if (!err) {
        setTyping(null)
        const r = await read(sessionId)
        setScreen(r.screen ?? null)
      }
      setBusy(false)
      setMessage(err)
      setTick((n) => n + 1)
    })
  }

  const dialog = screen?.dialog
  const asking = dialog !== undefined && dialog.options.length > 0
  // A panel a slash command opened is always shown, with its list (if it
  // has one) as buttons and its footer's keys under it. Its keys can change
  // settings, so a remote device needs the reply level for them.
  const panel = screen?.panel
  const remote = useRemote()
  const panelKeys = panel && can(remote, 'reply') ? panelButtons(panel) : []
  // A screen whose question could not be read is always shown.
  const showScreen = interactive || onClose !== undefined || screenOn || panel !== undefined || (screen !== null && !asking)
  const canType = typeKeys !== undefined
  return (
    <section className={interactive ? 'live-pane interactive' : 'live-pane'} aria-label="Terminal">
      <header className="live-head">
        <span>{panel ? panel.title || 'Panel' : asking && onClose === undefined ? 'Question' : 'Terminal'}</span>
        {canType && (
          <button
            type="button"
            className={interactive ? 'chip chip-button interactive-toggle on' : 'chip chip-button interactive-toggle'}
            aria-pressed={interactive}
            title={interactive ? 'Stop sending what you type to the session' : 'Type straight into the session: every key, Esc, Tab, Ctrl+C and arrows included'}
            onClick={() => {
              setInteractive(!interactive)
              setTypeNote(null)
            }}
          >
            Interactive
          </button>
        )}
        {showScreen && !interactive && (
          <button
            type="button"
            className="link-button color-toggle"
            aria-pressed={color}
            title="Show the screen in color, read-only"
            onClick={() => {
              localStorage.setItem(colorKey, color ? 'off' : 'on')
              setColor(!color)
            }}
          >
            {color ? 'Plain text' : 'Color'}
          </button>
        )}
        {!onClose && asking && !panel && (
          <button
            type="button"
            className="link-button"
            aria-pressed={!screenOn}
            title="Applies whenever a waiting session opens the terminal"
            onClick={() => {
              onScreenOn(!screenOn)
            }}
          >
            {screenOn ? 'Hide screen' : 'Show screen'}
          </button>
        )}
        {onClose && (
          <button type="button" className="link-button" onClick={onClose}>
            Hide
          </button>
        )}
      </header>
      {interactive && (
        <p className="interactive-note">
          Typing goes to the session, every key included. Turn Interactive off to stop.
        </p>
      )}
      {typeNote && (
        <p className="live-message">
          {typeNote.text}
          {typeNote.shell && (
            <button
              type="button"
              className="link-button"
              onClick={() => {
                setShellOk(true)
                setTypeNote(null)
              }}
            >
              Type in the shell anyway
            </button>
          )}
        </p>
      )}
      {showScreen &&
        (interactive || color ? (
          <StyledTerminal sessionId={sessionId} read={readStyled} onKeys={interactive ? onKeys : undefined} />
        ) : (
          <pre ref={pre} className="live-screen">
            {screen?.text ?? 'Reading the screen…'}
          </pre>
        ))}

      {dialog && dialog.options.length > 0 && (
        <div className="live-dialog">
          {dialog.steps && dialog.steps.length > 1 && (
            <div className="live-steps-row">
              <ol className="live-steps" aria-label="Questions">
                {dialog.steps.map((s, i) => {
                  const text = `${s.done ? '✓ ' : ''}${s.label}`
                  const cls = [s.done && 'done', s.current && 'current'].filter(Boolean).join(' ') || undefined
                  // Once the current question is known, any other is a click away.
                  const known = dialog.steps?.some((x) => x.current) ?? false
                  return (
                    <li key={s.label} className={cls} aria-current={s.current ? 'step' : undefined}>
                      {known && !s.current ? (
                        <button
                          type="button"
                          className="live-step"
                          disabled={busy}
                          title={s.submit ? 'Go to the review and submit' : `Go to ${s.label}`}
                          onClick={() => {
                            setTyping(null)
                            send({ action: 'tab', index: i, label: s.label })
                          }}
                        >
                          {text}
                        </button>
                      ) : (
                        text
                      )}
                    </li>
                  )
                })}
              </ol>
              {/* Answers are kept until Submit, so an earlier question can
                  be answered again. */}
              <span className="live-step-nav">
                <button
                  type="button"
                  className="link-button"
                  disabled={busy}
                  title="Go back to the previous question; its answer is kept until you change it"
                  onClick={() => {
                    setTyping(null)
                    send({ action: 'step', key: 'Left' })
                  }}
                >
                  ‹ Previous question
                </button>
                <button
                  type="button"
                  className="link-button"
                  disabled={busy}
                  title="Go to the next question without answering this one"
                  onClick={() => {
                    setTyping(null)
                    send({ action: 'step', key: 'Right' })
                  }}
                >
                  Next question ›
                </button>
              </span>
            </div>
          )}
          {dialog.question && !panel && <p className="live-question">{dialog.question}</p>}
          {dialog.multi && <p className="muted live-multi-hint">Tick each answer that applies, then Next.</p>}
          <div className="live-options">
            {dialog.options.map((o) => (
              <button
                key={o.index}
                type="button"
                className={['live-option', o.selected && 'selected', o.next && 'live-next', o.checked && 'checked'].filter(Boolean).join(' ')}
                disabled={busy}
                aria-pressed={o.checked}
                title={o.free ? (o.text ? 'Edit your typed answer' : 'Answer in your own words') : undefined}
                onClick={() => {
                  // A field that holds an earlier answer opens with it, to edit.
                  if (o.free) setTyping({ index: o.index, label: o.label, text: typing?.index === o.index ? typing.text : (o.text ?? '') })
                  else send({ action: 'choose', index: o.index, label: o.label })
                }}
              >
                {o.next ? (
                  <span className="live-option-index">→</span>
                ) : (
                  <span className="live-option-index">{o.number ?? o.index + 1}</span>
                )}
                {o.checked !== undefined && (
                  <span className="live-check" aria-hidden="true">
                    {o.checked ? '☑' : '☐'}
                  </span>
                )}{' '}
                <span className="live-option-text">
                  <span>
                    {o.label}
                    {o.answered && <span className="chip live-answered">Your answer</span>}
                  </span>
                  {o.description && <span className="live-option-desc">{o.description}</span>}
                </span>
              </button>
            ))}
          </div>
          {typing && (
            <form
              className="live-typed"
              onSubmit={(e) => {
                e.preventDefault()
                if (typing.text.trim()) send({ action: 'text', index: typing.index, label: typing.label, text: typing.text })
              }}
            >
              {/* A textarea so long answers wrap and the box grows; the
                  answer is still one line, since Enter submits it. */}
              <textarea
                {...asTyped}
                ref={answerBox}
                rows={1}
                aria-label="Your answer"
                placeholder="Your answer, sent as one line"
                autoFocus
                maxLength={2000}
                value={typing.text}
                onChange={(e) => {
                  setTyping({ ...typing, text: e.target.value.replace(/[\r\n]+/g, ' ') })
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') {
                    e.stopPropagation()
                    setTyping(null)
                  } else if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    e.currentTarget.form?.requestSubmit()
                  }
                }}
              />
              <button type="submit" className="send" disabled={busy || !typing.text.trim()}>
                Send answer
              </button>
              {(() => {
                // A typed answer to a question that takes several is ticked
                // like the others; this includes or leaves it out as it is.
                const o = dialog.options[typing.index]
                if (!dialog.multi || !o?.free || !o.text || o.label !== typing.label) return null
                return (
                  <button
                    type="button"
                    className="secondary"
                    disabled={busy}
                    onClick={() => {
                      send({ action: 'choose', index: o.index, label: o.label })
                    }}
                  >
                    {o.checked ? 'Leave it out' : 'Include it'}
                  </button>
                )
              })()}
              <button
                type="button"
                className="link-button"
                onClick={() => {
                  setTyping(null)
                }}
              >
                Cancel
              </button>
            </form>
          )}
          {!panel && (
            <button
              type="button"
              className="live-cancel"
              disabled={busy}
              onClick={() => {
                send({ action: 'key', key: 'Escape' })
              }}
            >
              Cancel (Esc)
            </button>
          )}
        </div>
      )}
      {panelKeys.length > 0 && (
        <div className="live-panel-keys" role="group" aria-label="Panel keys">
          {panelKeys.map((b) => (
            <button
              key={b.key}
              type="button"
              className="secondary"
              disabled={busy}
              title={b.title}
              onClick={() => {
                send({ action: 'panel', key: b.key })
              }}
            >
              {b.text}
            </button>
          ))}
        </div>
      )}
      {message && <p className="live-message">{message}</p>}
    </section>
  )
}
