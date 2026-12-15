import { afterEach, describe, expect, it, vi } from 'vitest'
import { batch, byteLength, KeyQueue } from './keyqueue'

describe('batch', () => {
  it('joins chunks and keeps escape sequences whole', () => {
    expect(batch(['a', '\x1b[A', 'b'])).toEqual(['a\x1b[Ab'])
    expect(batch(['abc', '\x1b[Z', 'de'], 5)).toEqual(['abc', '\x1b[Zde'])
  })

  it('counts bytes, not characters', () => {
    expect(byteLength('é')).toBe(2)
    expect(batch(['éé', 'é'], 4)).toEqual(['éé', 'é'])
  })

  it('drops a chunk too big to send on its own', () => {
    expect(batch(['x'.repeat(6), 'ok'], 5)).toEqual(['ok'])
    expect(batch([])).toEqual([])
  })
})

describe('KeyQueue', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('sends quick keys together, in order, one send at a time', async () => {
    vi.useFakeTimers()
    const sent: string[] = []
    let inFlight = 0
    let most = 0
    const q = new KeyQueue(async (d) => {
      inFlight++
      most = Math.max(most, inFlight)
      await Promise.resolve()
      sent.push(d)
      inFlight--
    })
    q.push('l')
    q.push('s')
    q.push('\r')
    expect(sent).toEqual([])
    await vi.advanceTimersByTimeAsync(20)
    q.push('\x03')
    await vi.advanceTimersByTimeAsync(20)
    expect(sent).toEqual(['ls\r', '\x03'])
    expect(most).toBe(1)
  })

  it('drops keys not yet sent', async () => {
    vi.useFakeTimers()
    const sent: string[] = []
    const q = new KeyQueue((d) => {
      sent.push(d)
      return Promise.resolve()
    })
    q.push('x')
    q.drop()
    await vi.advanceTimersByTimeAsync(50)
    expect(sent).toEqual([])
  })
})
