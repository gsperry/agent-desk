import type { SessionView, SourceStatus, State } from '../types'

// sourceOf is a session's non-local source, if it has one.
export function sourceOf(state: State | null | undefined, s: SessionView | null | undefined): SourceStatus | undefined {
  if (!s?.source) return undefined
  return state?.sources?.find((x) => x.name === s.source)
}

// sourceDown says why a session's source cannot be reached, or null.
export function sourceDown(state: State | null | undefined, s: SessionView | null | undefined): string | null {
  const src = sourceOf(state, s)
  if (src?.state !== 'unavailable') return null
  return `${src.name} is unavailable${src.error ? `: ${src.error}` : ''}`
}

// retryIn is the whole seconds until a source is tried again, at least 1.
export function retryIn(src: SourceStatus, now: number): number | null {
  if (!src.retryAt) return null
  const t = Date.parse(src.retryAt)
  if (Number.isNaN(t)) return null
  return Math.max(1, Math.ceil((t - now) / 1000))
}

// sourceBanner is the sidebar's line for an unavailable source.
export function sourceBanner(src: SourceStatus, now: number): string {
  const wait = retryIn(src, now)
  const retry = wait === null ? '' : ` Retrying in ${String(wait)} s.`
  return `${src.name} is unavailable${src.error ? `: ${src.error}` : '.'}${src.error ? '.' : ''}${retry} Its sessions below may be out of date.`
}

// spawnSources are the places a new session can start: this Mac ('') and
// every source that is answering.
export function spawnSources(state: State | null | undefined): string[] {
  return ['', ...(state?.sources ?? []).filter((s) => s.state === 'available').map((s) => s.name)]
}
