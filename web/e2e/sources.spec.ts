import { chmodSync, existsSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { port, token } from '../playwright.config'

const base = `http://127.0.0.1:${String(port)}`
const fixtures = join(import.meta.dirname, '..', '.e2e-fixtures')
const sourcesJson = join(fixtures, 'sources.json')
const ctr = join(fixtures, 'sources', 'ctr')
const stopped = join(ctr, 'stopped')
const snapshotPath = join(ctr, 'snapshot.json')

const nav = (page: Page) => page.getByRole('navigation', { name: 'Sessions' })

// The container source is switched on by writing sources.json, which Agent
// Desk reloads within two seconds, and off again afterwards, so the other
// tests see only local sessions.
test.beforeEach(() => {
  writeFileSync(sourcesJson, JSON.stringify({ sources: [{ name: 'ctr', prefix: ['docker', 'exec', '-i', 'ctr-demo'], projects: '${FIXTURES}/sources/ctr/claude/projects' }] }), { mode: 0o600 })
  chmodSync(sourcesJson, 0o600)
})

test.afterEach(async ({ page }) => {
  rmSync(sourcesJson, { force: true })
  rmSync(stopped, { force: true })
  await expect(nav(page).getByRole('button', { name: /^builder/ })).toHaveCount(0, { timeout: 6000 })
})

test('a container source shows beside local sessions and is driven from Agent Desk', async ({ page }) => {
  await page.goto(`${base}/s/a0000001#t=${token}`)
  // Both sources have a session a0000002; each keeps its own.
  await expect(nav(page).getByRole('button', { name: /^builder/ })).toBeVisible({ timeout: 6000 })
  await expect(nav(page).getByRole('heading', { name: /ctr · app/ })).toBeVisible()
  await expect(nav(page).getByRole('button', { name: /^web-compaction/ })).toBeVisible()
  await expect(nav(page).getByRole('button', { name: /^helper/ })).toBeVisible()

  await nav(page).getByRole('button', { name: /^builder/ }).click()
  await expect(page).toHaveURL(/\/s\/ctr\.c0000001$/)
  const main = page.getByRole('main')
  await expect(main.locator('.source-chip')).toHaveText('ctr')
  await expect(main.getByText('Creating it inside the container.')).toBeVisible()
  await expect(main.getByRole('button', { name: 'Changes', exact: true })).toHaveCount(0)
  await page.screenshot({ path: join(import.meta.dirname, '..', 'test-results', 'sources-session.png') })

  // The permission prompt is read from the container's pane and answered
  // through its tmux, with the container's id for the session.
  await page.getByRole('button', { name: /^1\s+Yes$/ }).click()
  await expect.poll(() => (existsSync(join(ctr, 'keys.log')) ? readFileSync(join(ctr, 'keys.log'), 'utf8') : '')).toMatch(/^c0000001 /m)

  // A prompt typed to the container session lands in its transcript.
  await nav(page).getByRole('button', { name: /^helper/ }).click()
  await expect(page).toHaveURL(/\/s\/ctr\.a0000002$/)
  await expect(main.getByText('Hello from the container.')).toBeVisible()
  const box = page.getByRole('textbox', { name: 'Reply to helper' })
  await box.fill(`It's "quoted"; and spaced`)
  await box.press('Enter')
  await expect(main.locator('.card.user').filter({ hasText: `It's "quoted"; and spaced` })).toBeVisible()
  expect(readFileSync(join(ctr, 'claude', 'projects', '-work-app', 'c2c2c2c2-0000-4000-8000-000000000002.jsonl'), 'utf8')).toContain(`It's \\"quoted\\"; and spaced`)
})

test('a stopped container marks only its source unavailable, and recovers', async ({ page }) => {
  await page.goto(`${base}/s/ctr.a0000002#t=${token}`)
  await expect(page.getByRole('textbox', { name: 'Reply to helper' })).toBeEnabled({ timeout: 6000 })
  writeFileSync(stopped, '')
  const banner = page.getByRole('status').filter({ hasText: 'ctr is unavailable' })
  await expect(banner).toContainText('container is not running')
  await expect(banner).toContainText(/Retrying in \d+ s/)
  await expect(nav(page).getByRole('button', { name: /^helper/ })).toHaveClass(/source-down/)
  await expect(nav(page).getByRole('button', { name: /^api-orchestrator/ })).not.toHaveClass(/source-down/)
  await expect(page.locator('.composer')).toContainText('ctr is unavailable')
  await page.screenshot({ path: join(import.meta.dirname, '..', 'test-results', 'sources-unavailable.png') })
  rmSync(stopped)
  await expect(banner).toHaveCount(0, { timeout: 35_000 })
  await expect(page.getByRole('textbox', { name: 'Reply to helper' })).toBeEnabled()
})

test('a container session going to waiting raises a notification', async ({ page }) => {
  await page.addInitScript(() => {
    const notes: string[] = []
    Object.assign(window, { __notes: notes })
    class FakeNotification {
      static permission = 'granted'
      static requestPermission() {
        return Promise.resolve('granted')
      }
      onclick: (() => void) | null = null
      constructor(title: string, opts?: { body?: string }) {
        notes.push(`${title} | ${opts?.body ?? ''}`)
      }
      close() {
        return undefined
      }
    }
    Object.assign(window, { Notification: FakeNotification })
  })
  const original = readFileSync(snapshotPath, 'utf8')
  try {
    await page.goto(`${base}/s/a0000001#t=${token}`)
    await expect(nav(page).getByRole('button', { name: /^helper/ })).toBeVisible({ timeout: 6000 })
    const snap = JSON.parse(original) as { sessions: { id: string; status: string }[] }
    const helper = snap.sessions.find((s) => s.id === 'a0000002')
    if (helper) helper.status = 'waiting'
    writeFileSync(snapshotPath, JSON.stringify(snap))
    await expect
      .poll(() => page.evaluate(() => (window as unknown as { __notes: string[] }).__notes), { timeout: 5000 })
      .toContain('◆ helper is waiting for you | ctr · app')
  } finally {
    writeFileSync(snapshotPath, original)
  }
})

test('Settings shows the sources read-only and the pasted image folder', async ({ page }) => {
  await page.goto(`${base}/s/a0000001#t=${token}`)
  await expect(nav(page).getByRole('button', { name: /^builder/ })).toBeVisible({ timeout: 6000 })
  await page.getByRole('button', { name: 'Settings' }).click()
  const list = page.getByRole('list', { name: 'Sources' })
  await expect(list).toContainText('local')
  await expect(list).toContainText('ctr')
  await expect(list).toContainText('["docker","exec","-i","ctr-demo"]')
  await expect(list).toContainText(join('sources', 'ctr', 'claude', 'projects'))
  await expect(page.locator('.paste-dir')).toContainText('pastes')
  await page.screenshot({ path: join(import.meta.dirname, '..', 'test-results', 'sources-settings.png') })
})

test('a new session can start in the container, with a path inside it', async ({ page }) => {
  const original = readFileSync(snapshotPath, 'utf8')
  try {
    await page.goto(`${base}/s/a0000001#t=${token}`)
    await expect(nav(page).getByRole('button', { name: /^builder/ })).toBeVisible({ timeout: 6000 })
    await nav(page).getByRole('button', { name: 'New session', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'New session' })
    await dialog.getByRole('combobox', { name: 'Runs on' }).selectOption('ctr')
    const dir = dialog.getByRole('combobox', { name: 'Directory' })
    await expect(dir).toHaveValue('')
    await expect(dir).toHaveAttribute('placeholder', '/path/inside/ctr')
    await dir.fill('~/app')
    await expect(dialog.locator('.form-error')).toContainText('Use a full path inside ctr')
    await dir.fill('/work/app')
    await dialog.getByRole('textbox', { name: 'Name' }).fill('fresh-in-ctr')
    await dialog.getByRole('button', { name: 'Start' }).click()
    await expect(page).toHaveURL(/\/s\/ctr\.[0-9a-f]{8}$/)
    await expect(page.getByRole('main').getByRole('heading', { name: 'fresh-in-ctr' })).toBeVisible()
    const snap = JSON.parse(readFileSync(snapshotPath, 'utf8')) as { sessions: { name: string; directory: string }[] }
    expect(snap.sessions.find((s) => s.name === 'fresh-in-ctr')?.directory).toBe('/work/app')
  } finally {
    writeFileSync(snapshotPath, original)
  }
})
