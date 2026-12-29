import { existsSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { port, token } from '../playwright.config'

const base = `http://127.0.0.1:${String(port)}`
const keysLog = join(import.meta.dirname, '..', '.e2e-fixtures', 'keys.log')

async function open(page: Page, sessionId: string) {
  await page.goto(`${base}/s/${sessionId}#t=${token}`)
}

function keys(): string {
  return existsSync(keysLog) ? readFileSync(keysLog, 'utf8') : ''
}

test.beforeEach(() => {
  rmSync(keysLog, { force: true })
})

test('a waiting session shows its prompt with a button per option', async ({ page }) => {
  await open(page, 'a0000002')
  const pane = page.getByRole('region', { name: 'Terminal' })
  await expect(pane.getByText('Do you want to proceed?').first()).toBeVisible()
  const options = pane.locator('.live-option')
  await expect(options).toHaveCount(4)
  await expect(options.first()).toHaveClass(/selected/)
  await options.filter({ hasText: /^4 No$/ }).click()
  await expect.poll(keys).toBe('a0000002 Down Down Down Enter\n')
})

test('Cancel presses Escape', async ({ page }) => {
  await open(page, 'a0000002')
  await page.getByRole('button', { name: 'Cancel (Esc)' }).click()
  await expect.poll(keys).toBe('a0000002 Escape\n')
})

test('the Terminal button shows any running session and Hide closes it', async ({ page }) => {
  await open(page, 'a0000001')
  const pane = page.getByRole('region', { name: 'Terminal' })
  await expect(pane).toBeHidden()
  await page.getByRole('button', { name: 'Terminal' }).click()
  await expect(pane.locator('.live-screen')).toContainText('❯')
  await pane.getByRole('button', { name: 'Hide' }).click()
  await expect(pane).toBeHidden()
})

test('a reply refused for a dialog opens the terminal', async ({ page }) => {
  await open(page, 'a0000008')
  await page.getByRole('textbox', { name: /Reply to/ }).fill('anything')
  await page.getByRole('button', { name: 'Send', exact: true }).click()
  const pane = page.getByRole('region', { name: 'Terminal' })
  await expect(pane.locator('.live-option')).toHaveCount(2)
})

test('the terminal shows the screen in color, read-only, and keeps the answer buttons', async ({ page }) => {
  await open(page, 'a0000002')
  const pane = page.getByRole('region', { name: 'Terminal' })
  await pane.getByRole('button', { name: 'Show screen' }).click()
  await pane.getByRole('button', { name: 'Color' }).click()
  const screen = pane.locator('.xterm-rows')
  await expect(screen).toContainText('Do you want to proceed?')
  await expect(pane.locator('.live-screen')).toHaveCount(0)
  await expect(pane.getByRole('button', { name: /^1 Yes/ })).toBeVisible()
  // Typing into the terminal sends nothing.
  await pane.locator('.xterm').click()
  await page.keyboard.type('x')
  await page.keyboard.press('Enter')
  expect(keys()).toBe('')
  // The choice is remembered.
  await page.reload()
  await expect(page.getByRole('region', { name: 'Terminal' }).locator('.xterm-rows')).toContainText('Do you want to proceed?')
  await page.getByRole('region', { name: 'Terminal' }).getByRole('button', { name: 'Plain text' }).click()
  await expect(page.getByRole('region', { name: 'Terminal' }).locator('.live-screen')).toContainText('Do you want to proceed?')
})

test('a "Type something" option takes a typed answer, and "Chat about this" is a button', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-free-initial.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await expect(pane.getByRole('button', { name: /^4 Chat about this/ })).toBeEnabled()
    await pane.getByRole('button', { name: /^3 Type something/ }).click()
    await pane.getByRole('textbox', { name: 'Your answer' }).fill('Green, with a hint of teal')
    await pane.getByRole('button', { name: 'Send answer' }).click()
    await expect(pane.getByRole('textbox', { name: 'Your answer' })).toHaveCount(0)
    // Two moves onto the text field, then the text through agent-manager type.
    await expect.poll(keys).toBe('a0000002 Down Down\n')
    await expect(page.getByRole('main').locator('.card.user').filter({ hasText: 'Green, with a hint of teal' })).toBeVisible()
  } finally {
    writeFileSync(panePath, original)
  }
})

test('a question shows without the raw screen until asked, and the choice is remembered', async ({ page }) => {
  await open(page, 'a0000002')
  const pane = page.getByRole('region', { name: 'Terminal' })
  await expect(pane.locator('.live-head')).toContainText('Question')
  await expect(pane.locator('.live-option')).toHaveCount(4)
  await expect(pane.locator('.live-screen')).toHaveCount(0)
  await expect(pane.getByRole('button', { name: 'Color' })).toHaveCount(0)
  await pane.getByRole('button', { name: 'Show screen' }).click()
  await expect(pane.locator('.live-screen')).toBeVisible()
  // Remembered across reloads and sessions.
  await page.reload()
  await expect(pane.locator('.live-screen')).toBeVisible()
  await pane.getByRole('button', { name: 'Hide screen' }).click()
  await expect(pane.locator('.live-screen')).toHaveCount(0)
  await expect(pane.locator('.live-option')).toHaveCount(4)
  // The Terminal button still shows the screen of any session.
  await open(page, 'a0000001')
  const main = page.getByRole('main')
  await main.getByRole('button', { name: 'Terminal' }).click()
  await expect(pane.locator('.live-screen')).toBeVisible()
  await expect(pane.getByRole('button', { name: 'Hide screen' })).toHaveCount(0)
})

test('Enter or Cmd+Enter submits a typed answer', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-free-initial.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await pane.getByRole('button', { name: /^3 Type something/ }).click()
    const box = pane.getByRole('textbox', { name: 'Your answer' })
    const oneRow = (await box.boundingBox())?.height ?? 0
    // A long answer wraps and the box grows to show all of it.
    await box.fill('Blue, '.repeat(60))
    await expect.poll(async () => (await box.boundingBox())?.height ?? 0).toBeGreaterThan(oneRow * 2)
    await box.fill('Blue')
    await box.press('ControlOrMeta+Enter')
    await expect(box).toHaveCount(0)
    await expect.poll(keys).toBe('a0000002 Down Down\n')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('a question wrapped over several terminal lines is shown whole', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  const sep = '─'.repeat(60)
  writeFileSync(
    panePath,
    [
      sep,
      ' ☐ Target',
      'Which environment should the release go to first? Staging',
      'runs the full suite, production skips it.',
      '❯ 1. Staging',
      '  2. Production',
      '  3. Type something.',
      sep,
      '  4. Chat about this',
      'Enter to select · ↑/↓ to navigate · Esc to cancel',
    ].join('\n'),
  )
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await expect(pane.locator('.live-question')).toHaveText(
      'Which environment should the release go to first? Staging runs the full suite, production skips it.',
    )
  } finally {
    writeFileSync(panePath, original)
  }
})

test('a several-answer question shows checkboxes and Next, and keys land on the right row', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-multi.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await expect(pane.locator('.live-question')).toHaveText(
      'Release window for the docs site: which checks do you want before it ships? Everything runs again after the deploy.',
    )
    await expect(pane.getByText('Tick each answer that applies, then Next.')).toBeVisible()
    await expect(pane.locator('.live-option')).toHaveCount(7)
    await expect(pane.locator('.live-next')).toHaveText(/Next/)
    await expect(pane.getByRole('button', { name: /^6\s+Chat about this/ })).toBeVisible()
    await expect(pane.locator('.live-option-desc').first()).toHaveText('Follow every link in the built site and report the broken ones.')
    // Chat about this sits past Next: six presses down.
    await pane.getByRole('button', { name: /Chat about this/ }).click()
    await expect.poll(keys).toBe('a0000002 Down Down Down Down Down Down Enter\n')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('a prompt with several questions shows its steps and moves between them', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-multi-ticked.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const steps = page.getByRole('region', { name: 'Terminal' }).getByRole('list', { name: 'Questions' })
    await expect(steps.getByRole('listitem')).toHaveText(['✓ Checks', 'Timing', 'Submit'])
    await expect(page.getByRole('region', { name: 'Terminal' }).getByRole('button', { name: /Link check/ })).toHaveAttribute('aria-pressed', 'true')
    // An earlier question can be answered again before Submit.
    const pane = page.getByRole('region', { name: 'Terminal' })
    await pane.getByRole('button', { name: '‹ Previous question' }).click()
    await expect.poll(keys).toBe('a0000002 Left\n')
    await pane.getByRole('button', { name: 'Next question ›' }).click()
    await expect.poll(keys).toBe('a0000002 Left\na0000002 Right\n')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('an answer typed before going back opens to edit, not to send', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-typed-back.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await pane.getByRole('button', { name: /Medium, about 40 cm/ }).click()
    await expect(pane.getByRole('textbox', { name: 'Your answer' })).toHaveValue('Medium, about 40 cm')
    // Opening the box presses nothing.
    expect(keys()).toBe('')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('a typed answer to a several-answer question opens to edit, with a way to tick it', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-multi-typed-back.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await pane.getByRole('button', { name: /Security scan/ }).click()
    await expect(pane.getByRole('textbox', { name: 'Your answer' })).toHaveValue('Security scan')
    await pane.getByRole('button', { name: 'Include it' }).click()
    // Three rows down to the field, then Enter ticks it.
    await expect.poll(keys).toBe('a0000002 Down Down Down Enter\n')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('the current question is marked, and another is one click away', async ({ page }) => {
  const dir = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes')
  const testdata = join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata')
  const panePath = join(dir, 'a0000002.txt')
  const ansiPath = join(dir, 'a0000002.ansi')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(testdata, 'askq-3tabs-q1.txt'), 'utf8'))
  writeFileSync(ansiPath, readFileSync(join(testdata, 'askq-3tabs-q1.ansi'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const steps = page.getByRole('region', { name: 'Terminal' }).getByRole('list', { name: 'Questions' })
    await expect(steps.locator('[aria-current="step"]')).toHaveText('Size')
    await steps.getByRole('button', { name: 'Color' }).click()
    await expect.poll(keys).toBe('a0000002 Right Right\n')
  } finally {
    writeFileSync(panePath, original)
    rmSync(ansiPath, { force: true })
  }
})

test('back on an answered question, the earlier answer is marked', async ({ page }) => {
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'askq-typed-back.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await expect(pane.locator('.live-option').filter({ hasText: 'Your answer' })).toHaveCount(1)
    await expect(pane.locator('.live-option').filter({ hasText: 'Your answer' })).toContainText('Medium, about 40 cm')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('a working session shows its live activity, and Interrupt presses Escape', async ({ page }) => {
  await open(page, 'a0000001')
  const activity = page.getByRole('status', { name: 'Agent activity' })
  await expect(activity).toContainText('Working')
  await activity.getByRole('button', { name: 'Interrupt' }).click()
  await expect.poll(keys).toBe('a0000001 Escape\n')
  // Claude Code records the interrupt but writes no end of turn, so
  // agent-manager keeps reporting working; the transcript decides.
  const transcriptPath = join(import.meta.dirname, '..', '.e2e-fixtures', 'claude', 'projects', '-home-dev-src-api', '001d8e4b-ce59-42da-b222-bf4ddaa3f1e8.jsonl')
  const original = readFileSync(transcriptPath, 'utf8')
  try {
    writeFileSync(
      transcriptPath,
      original +
        '{"type":"user","uuid":"e2e-int-1","timestamp":"2026-12-02T10:00:00Z","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}\n' +
        '{"type":"queue-operation","operation":"enqueue","timestamp":"2026-12-02T10:00:01Z"}\n',
    )
    const head = page.locator('.session-head')
    await expect(head.locator('.status-chip')).toHaveText('interrupted')
    await expect(activity).toHaveCount(0)
    await expect(page.getByRole('textbox', { name: /Reply to/ })).toHaveAttribute('placeholder', 'Interrupted. Tell the agent what to do instead.')
    await expect(page.getByRole('navigation', { name: 'Sessions' }).getByRole('button', { name: /Needs you/ })).toContainText('Needs you')
  } finally {
    writeFileSync(transcriptPath, original)
  }
  await expect(page.locator('.session-head .status-chip')).toHaveText('working')
  // An idle session has no activity row.
  await open(page, 'a0000004')
  await expect(page.getByRole('status', { name: 'Agent activity' })).toHaveCount(0)
})

test('Cancel is refused when no question is on screen', async ({ page }) => {
  const res = await page.request.post(`${base}/api/sessions/a0000004/answer`, {
    headers: { Authorization: `Bearer ${token}`, Origin: base, 'Content-Type': 'application/json' },
    data: { action: 'key', key: 'Escape' },
  })
  expect(res.status()).toBe(409)
  expect(keys()).toBe('')
})

test('a session left at waiting with no question on screen takes a reply, and the pane stays closed', async ({ page }) => {
  // agent-manager keeps "waiting" after a declined question; the screen is
  // back at the empty prompt.
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  rmSync(panePath)
  try {
    await open(page, 'a0000002')
    const box = page.getByRole('textbox', { name: /Reply to/ })
    await expect(box).toHaveAttribute('placeholder', 'Reply to web-compaction')
    await expect(page.getByRole('region', { name: 'Terminal' })).toHaveCount(0)
    await box.fill('Go with the second option.')
    await box.press('Enter')
    await expect(box).toHaveValue('')
    await expect(page.getByRole('main').locator('.card.user').filter({ hasText: 'Go with the second option.' })).toBeVisible()
  } finally {
    writeFileSync(panePath, original)
  }
})

test('during a question, the Terminal button shows and hides the raw screen', async ({ page }) => {
  await open(page, 'a0000002')
  const pane = page.getByRole('region', { name: 'Terminal' })
  const terminal = page.getByRole('main').getByRole('button', { name: 'Terminal' })
  await expect(pane.locator('.live-option')).toHaveCount(4)
  await expect(pane.locator('.live-screen')).toHaveCount(0)
  await terminal.click()
  await expect(pane.locator('.live-screen')).toBeVisible()
  await expect(terminal).toHaveAttribute('aria-pressed', 'true')
  await terminal.click()
  await expect(pane.locator('.live-screen')).toHaveCount(0)
  await expect(pane.locator('.live-option')).toHaveCount(4)
})

test('a panel a slash command opened shows on an idle session, and its footer keys work', async ({ page }) => {
  // agent-manager reports the session idle while /mcp is open; the screen
  // shows the panel.
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000004.txt')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'panel-mcp.txt'), 'utf8'))
  try {
    await open(page, 'a0000004')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await expect(pane.locator('.live-head')).toContainText('MCP servers')
    await expect(pane.locator('.live-screen')).toContainText('plugin:tracker:tracker')
    const keysGroup = pane.getByRole('group', { name: 'Panel keys' })
    await expect(keysGroup.getByRole('button')).toHaveText(['↑', '↓', 'Enter · view', 'Esc · close'])
    await keysGroup.getByRole('button', { name: 'Esc · close' }).click()
    await expect.poll(keys).toBe('a0000004 Escape\n')
  } finally {
    rmSync(panePath, { force: true })
  }
})

test('a Claude Code 2.1.347 panel, in lowercase, shows on a session left at waiting', async ({ page }) => {
  // Declining a prompt can leave agent-manager's status at waiting; /mcp
  // opened then is a panel, not a question.
  const panePath = join(import.meta.dirname, '..', '.e2e-fixtures', 'panes', 'a0000002.txt')
  const original = readFileSync(panePath, 'utf8')
  writeFileSync(panePath, readFileSync(join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'panel-mcp-2347.txt'), 'utf8'))
  try {
    await open(page, 'a0000002')
    const pane = page.getByRole('region', { name: 'Terminal' })
    await expect(pane.locator('.live-head')).toContainText('MCP servers')
    const keysGroup = pane.getByRole('group', { name: 'Panel keys' })
    await expect(keysGroup.getByRole('button')).toHaveText(['↑', '↓', 'Enter · view', 'Esc · close'])
    await keysGroup.getByRole('button', { name: 'Enter · view' }).click()
    await expect.poll(keys).toBe('a0000002 Enter\n')
  } finally {
    writeFileSync(panePath, original)
  }
})

test('Interactive sends what is typed in the terminal, and a paste as one paste', async ({ page }) => {
  await open(page, 'a0000001')
  await page.getByRole('button', { name: 'Terminal' }).click()
  const pane = page.getByRole('region', { name: 'Terminal' })
  const toggle = pane.getByRole('button', { name: 'Interactive' })
  await expect(toggle).toHaveAttribute('aria-pressed', 'false')
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-pressed', 'true')
  await expect(pane).toContainText('Typing goes to the session')
  const term = pane.getByRole('application', { name: /Interactive terminal/ })
  await expect(term).toBeVisible()
  await pane.locator('.xterm').click()
  await page.keyboard.type('ls')
  await page.keyboard.press('Enter')
  await page.keyboard.press('Shift+Tab')
  // Esc goes to the session, not to Agent Desk: the pane stays open.
  await page.keyboard.press('Escape')
  const hex = () =>
    keys()
      .split('\n')
      .filter((l) => l.startsWith('a0000001 raw '))
      .map((l) => l.slice('a0000001 raw '.length))
      .join('')
  await expect.poll(hex).toBe('6c730d1b5b5a1b')
  await expect(term).toBeVisible()

  // A paste arrives whole, newline and all, as one paste.
  await term.evaluate((el) => {
    const dt = new DataTransfer()
    dt.setData('text/plain', 'two\nlines')
    el.querySelector('textarea')?.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
  })
  await expect.poll(keys).toContain('a0000001 paste "two\\nlines"\n')

  // Off again, the pane is back to the read-only screen and typing sends
  // nothing.
  await toggle.click()
  await expect(pane.locator('.live-screen')).toBeVisible()
  await expect(term).toHaveCount(0)
  const before = keys()
  await pane.locator('.live-screen').click()
  await page.keyboard.type('zz')
  await page.waitForTimeout(300)
  expect(keys()).toBe(before)
})

test('a new session stopped at the trust question reads waiting and offers its answers', async ({ page }) => {
  const fixtures = join(import.meta.dirname, '..', '.e2e-fixtures')
  const snapshotPath = join(fixtures, 'snapshot.json')
  const panePath = join(fixtures, 'panes', 'a0000005.txt')
  const original = readFileSync(snapshotPath, 'utf8')
  const screen = join(import.meta.dirname, '..', '..', 'internal', 'pane', 'testdata', 'trust-2356.txt')
  try {
    writeFileSync(panePath, readFileSync(screen, 'utf8'))
    // agent-manager reports idle: no hook runs before the folder is trusted.
    const snap = JSON.parse(original) as { sessions: { id: string; status: string }[] }
    const fresh = snap.sessions.find((s) => s.id === 'a0000005')
    if (fresh) fresh.status = 'idle'
    writeFileSync(snapshotPath, JSON.stringify(snap))
    await open(page, 'a0000005')
    const main = page.getByRole('main')
    await expect(main.locator('.status-chip')).toHaveText('waiting')
    await expect(main.getByText('Trust this folder?')).toBeVisible()
    await expect(main.getByRole('button', { name: /Yes, I trust this folder/ })).toBeVisible()
    await expect(main.getByRole('button', { name: /No, exit/ })).toBeVisible()
    if (process.env.TRUST_SHOT) await page.screenshot({ path: process.env.TRUST_SHOT })
  } finally {
    writeFileSync(snapshotPath, original)
    rmSync(panePath, { force: true })
  }
})
