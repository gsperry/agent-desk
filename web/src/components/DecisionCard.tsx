import { useState } from 'react'
import type { Decision } from '../model/decision'
import { Markdown } from '../render/Markdown'

interface Props {
  decision: Decision
  // onChoose puts the answer in the reply box; undefined where replies
  // are off.
  onChoose?: (index: number) => void
}

// DecisionCard is a decision the agent shows in a pane beside its chat. It
// stays while the user asks about it. As in the pane, choosing only fills
// the reply; sending it is the answer.
export function DecisionCard({ decision: d, onChoose }: Props) {
  const [open, setOpen] = useState(true)
  const recommended = d.recommended === undefined ? undefined : d.options[d.recommended]
  return (
    <section className="decision" aria-label="Your decision">
      <div className="live-head">
        <span>Your decision</span>
        <button
          type="button"
          className="link-button"
          aria-expanded={open}
          onClick={() => {
            setOpen(!open)
          }}
        >
          {open ? 'Collapse' : 'Expand'}
        </button>
      </div>
      <p className="live-question">{d.question}</p>
      {open && (
        <>
          {d.background && <Markdown text={d.background} />}
          <div className="live-options">
            {d.options.map((o, i) => (
              <button
                key={o.letter}
                type="button"
                className="live-option"
                disabled={!onChoose}
                onClick={() => {
                  onChoose?.(i)
                }}
              >
                <span className="live-option-index">{o.letter}</span>
                <span className="live-option-text">
                  <span>
                    {o.label}
                    {i === d.recommended ? ' (recommended)' : ''}
                  </span>
                  {o.effect && <span className="live-option-desc">{o.effect}</span>}
                </span>
              </button>
            ))}
          </div>
          {d.why && (
            <p className="decision-why">
              {recommended ? `Why ${recommended.letter}: ` : ''}
              {d.why}
            </p>
          )}
          {onChoose && <p className="decision-hint">Ask anything first. Choosing fills your reply; Send answers.</p>}
        </>
      )}
    </section>
  )
}
