import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useEffect, useRef, useState } from 'react'
import { screenSize } from '../model/terminal'

interface Props {
  sessionId: string
  read: (id: string) => Promise<{ screen?: string; message?: string }>
  // onKeys, when set, makes the terminal interactive: what is typed here
  // goes to it as the terminal produces it, and a paste as one paste.
  onKeys?: (data: string, paste: boolean) => void
}

// The screen is read this often, and faster while the terminal takes keys,
// so typing shows promptly.
const refreshMs = 1000
const interactiveRefreshMs = 250

// StyledTerminal shows the agent's screen in color. It is read-only unless
// onKeys is set, when what is typed here reaches the session.
export function StyledTerminal({ sessionId, read, onKeys }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<Terminal | null>(null)
  const [message, setMessage] = useState<string | null>(null)

  useEffect(() => {
    if (!box.current) return
    const style = getComputedStyle(document.documentElement)
    const t = new Terminal({
      disableStdin: true,
      convertEol: true,
      cursorBlink: false,
      cursorInactiveStyle: 'none',
      scrollback: 0,
      fontSize: 12,
      fontFamily: style.getPropertyValue('--font-mono').trim() || 'ui-monospace, Menlo, monospace',
      theme: terminalTheme(),
    })
    t.open(box.current)
    term.current = t
    // The terminal draws its own colors, so a theme change is passed on.
    const watch = new MutationObserver(() => {
      t.options.theme = terminalTheme()
    })
    watch.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    return () => {
      watch.disconnect()
      t.dispose()
      term.current = null
    }
  }, [])

  // Typing: input goes to onKeys; a paste is caught before the terminal
  // turns it into keys, so its newlines do not press Enter; keys stay in
  // the terminal instead of reaching Agent Desk's own shortcuts.
  const interactive = onKeys !== undefined
  const keys = useRef(onKeys)
  useEffect(() => {
    keys.current = onKeys
  }, [onKeys])
  useEffect(() => {
    const t = term.current
    const b = box.current
    if (!t || !b || !interactive) return
    t.options.disableStdin = false
    const data = t.onData((d) => {
      keys.current?.(d, false)
    })
    const paste = (e: ClipboardEvent) => {
      const text = e.clipboardData?.getData('text/plain') ?? ''
      e.preventDefault()
      e.stopPropagation()
      if (text) keys.current?.(text, true)
    }
    const stop = (e: KeyboardEvent) => {
      if (!e.metaKey) e.stopPropagation()
    }
    b.addEventListener('paste', paste, true)
    b.addEventListener('keydown', stop)
    t.focus()
    return () => {
      data.dispose()
      b.removeEventListener('paste', paste, true)
      b.removeEventListener('keydown', stop)
      t.options.disableStdin = true
    }
  }, [interactive])

  useEffect(() => {
    let live = true
    let timer: ReturnType<typeof setTimeout> | undefined
    let last = ''
    const tick = () => {
      void read(sessionId).then((r) => {
        if (!live) return
        setMessage(r.message ?? null)
        const t = term.current
        if (r.screen !== undefined && t && r.screen !== last) {
          last = r.screen
          const { cols, rows } = screenSize(r.screen)
          if (t.cols !== cols || t.rows !== rows) t.resize(cols, rows)
          // Home, clear, then the screen without its final newline, so the
          // last line does not scroll the first one away. The terminal's own
          // cursor is hidden: it would sit wherever the text ended.
          t.write('\x1b[H\x1b[2J\x1b[0m' + r.screen.replace(/\n+$/, '') + '\x1b[?25l', () => {
            // Keep the bottom of the screen, where prompts are, in view.
            const b = box.current
            if (b) b.scrollTop = b.scrollHeight
          })
        }
        timer = setTimeout(tick, interactive ? interactiveRefreshMs : refreshMs)
      })
    }
    tick()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [sessionId, read, interactive])

  return (
    <div className="styled-terminal">
      <div
        ref={box}
        className={interactive ? 'styled-terminal-box interactive' : 'styled-terminal-box'}
        aria-label={interactive ? 'Interactive terminal: typing goes to the session' : 'Terminal screen in color'}
        role={interactive ? 'application' : 'img'}
      />
      {message && <p className="live-message">{message}</p>}
    </div>
  )
}

// terminalTheme is the theme's surface and text colors for xterm.
function terminalTheme() {
  const style = getComputedStyle(document.documentElement)
  return { background: style.getPropertyValue('--surface').trim() || '#ede9e2', foreground: style.getPropertyValue('--text').trim() || '#2b2621' }
}
