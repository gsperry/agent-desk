// The server takes at most this many bytes of typed keys at once.
export const maxKeyBytes = 4096

const encoder = new TextEncoder()

export function byteLength(s: string): number {
  return encoder.encode(s).length
}

// batch joins chunks of typed input, each as the terminal produced it, into
// as few sends as fit the limit. A chunk is never split, so an escape
// sequence such as an arrow key always arrives whole; a chunk over the
// limit on its own is dropped.
export function batch(chunks: string[], limit = maxKeyBytes): string[] {
  const out: string[] = []
  let cur = ''
  let size = 0
  for (const c of chunks) {
    const n = byteLength(c)
    if (n > limit) continue
    if (size + n > limit && cur) {
      out.push(cur)
      cur = ''
      size = 0
    }
    cur += c
    size += n
  }
  if (cur) out.push(cur)
  return out
}

// KeyQueue gathers keystrokes for a moment and sends them in order, one
// send at a time, so fast typing is a few requests and never reorders.
export class KeyQueue {
  private chunks: string[] = []
  private timer: ReturnType<typeof setTimeout> | undefined
  private sending: Promise<void> = Promise.resolve()

  private readonly send: (data: string) => Promise<void>
  private readonly delayMs: number

  constructor(send: (data: string) => Promise<void>, delayMs = 15) {
    this.send = send
    this.delayMs = delayMs
  }

  push(data: string) {
    this.chunks.push(data)
    if (this.timer === undefined) {
      this.timer = setTimeout(() => {
        void this.flush()
      }, this.delayMs)
    }
  }

  flush(): Promise<void> {
    clearTimeout(this.timer)
    this.timer = undefined
    const batches = batch(this.chunks)
    this.chunks = []
    for (const b of batches) {
      this.sending = this.sending.then(() => this.send(b)).catch(() => undefined)
    }
    return this.sending
  }

  // drop discards keys not yet sent, as when the user turns typing off.
  drop() {
    clearTimeout(this.timer)
    this.timer = undefined
    this.chunks = []
  }
}
