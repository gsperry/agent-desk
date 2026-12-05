import { existsSync, readFileSync, rmSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { port, token } from '../playwright.config'

const base = `http://127.0.0.1:${String(port)}`
const openLog = join(import.meta.dirname, '..', '.e2e-fixtures', 'open.log')

async function open(page: Page, sessionId: string) {
  await page.goto(`${base}/s/${sessionId}#t=${token}`)
}

function opened(): string {
  return existsSync(openLog) ? readFileSync(openLog, 'utf8') : ''
}

test.beforeEach(() => {
  rmSync(openLog, { force: true })
})

test('settings change the theme, font size and width, and persist', async ({ page }) => {
  await open(page, 'a0000009')
  await page.getByRole('button', { name: 'Settings' }).click()
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await dialog.getByRole('radio', { name: 'Dark' }).click()
  await dialog.getByRole('button', { name: 'Larger text' }).click()
  await dialog.getByRole('button', { name: 'Larger text' }).click()
  await dialog.getByRole('radio', { name: 'Wide' }).click()
  const root = page.locator('html')
  // Dark shows the dark theme, Ember unless another is picked.
  await expect(root).toHaveAttribute('data-theme', 'ember')
  await expect(root).toHaveAttribute('data-mode', 'dark')
  await dialog.getByRole('radiogroup', { name: 'Dark theme' }).getByRole('radio', { name: 'Graphite' }).click()
  await expect(root).toHaveAttribute('data-theme', 'graphite')
  const bg = () => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--bg').trim())
  expect(await bg()).toBe('#1c1c1c')
  const vars = () =>
    page.evaluate(() => {
      const s = document.documentElement.style
      return [s.getPropertyValue('--font-size'), s.getPropertyValue('--reading-width')]
    })
  expect(await vars()).toEqual(['17px', '60rem'])
  await page.reload()
  await expect(root).toHaveAttribute('data-theme', 'graphite')
  expect(await vars()).toEqual(['17px', '60rem'])
})

test('the saved theme is applied before the app starts, and System follows the system', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' })
  await open(page, 'a0000009')
  const root = page.locator('html')
  await expect(root).toHaveAttribute('data-theme', 'ember')
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(root).toHaveAttribute('data-theme', 'paper')
  await expect(root).toHaveAttribute('data-mode', 'light')
  // The theme script sets the attributes from saved prefs before any app code runs.
  await page.evaluate(() => {
    localStorage.setItem('agent-desk:view', JSON.stringify({ v: 2, theme: 'light', lightTheme: 'classic' }))
  })
  await page.route('**/assets/*.js', (route) => route.abort())
  await page.reload()
  await expect(root).toHaveAttribute('data-theme', 'classic')
})

test('collapse defaults decide how tool calls start', async ({ page }) => {
  await open(page, 'a0000009')
  const bash = page.locator('.tool').filter({ hasText: 'Say hello' })
  await expect(bash.locator('.tool-body')).toHaveCount(0)
  await page.getByRole('button', { name: 'Settings' }).click()
  await page.getByRole('radiogroup', { name: 'Shell commands' }).getByRole('radio', { name: 'Expanded' }).click()
  await page.getByRole('button', { name: 'Done' }).click()
  await page.reload()
  await expect(bash.locator('.tool-body')).toContainText('hello-from-bash')
})

test('Command-click opens VS Code; a plain click views the file', async ({ page }) => {
  await open(page, 'a0000009')
  await page.getByRole('button', { name: '/etc/hosts', exact: true }).click({ modifiers: ['ControlOrMeta'] })
  await expect.poll(opened).toBe('code -g /etc/hosts\n')
  const read = page.locator('.tool').filter({ hasText: 'Read' })
  await read.hover()
  await read.getByRole('button', { name: 'Open' }).click({ modifiers: ['ControlOrMeta'] })
  await expect.poll(opened).toBe('code -g /etc/hosts\ncode -g /etc/hosts:3\n')
  await page.getByRole('button', { name: '/nonexistent/missing.go', exact: true }).click()
  const viewer = page.getByRole('region', { name: 'File /nonexistent/missing.go' })
  await expect(viewer).toContainText('does not exist')
  await page.keyboard.press('Escape')
  await expect(viewer).toHaveCount(0)
  expect(opened()).toBe('code -g /etc/hosts\ncode -g /etc/hosts:3\n')
})

test('search finds a phrase, shows it in context and opens the session', async ({ page }) => {
  await open(page, 'a0000001')
  await expect(page.getByRole('navigation', { name: 'Sessions' }).getByText('files-demo')).toBeVisible()
  await page.keyboard.press('/')
  await expect(page.getByRole('searchbox', { name: 'Search transcripts' })).toBeFocused()
  await page.keyboard.type('unique-search-phrase')
  const results = page.getByRole('main', { name: 'Search results' })
  const hit = results.locator('.hit').filter({ hasText: 'files-demo' })
  await expect(hit).toHaveCount(1)
  await expect(hit.locator('mark')).toHaveText('unique-search-phrase')
  await hit.locator('.hit-row').click()
  await expect(hit.locator('.hit-target')).toContainText('unique-search-phrase')
  await hit.getByRole('button', { name: 'Open session' }).click()
  await expect(page).toHaveURL(/\/s\/a0000009$/)
  await expect(results).toBeHidden()
  await expect(page.getByRole('searchbox', { name: 'Search transcripts' })).toHaveValue('')
})

test('Escape clears the search', async ({ page }) => {
  await open(page, 'a0000001')
  const box = page.getByRole('searchbox', { name: 'Search transcripts' })
  await box.fill('unique-search-phrase')
  await expect(page.getByRole('main', { name: 'Search results' })).toBeVisible()
  await box.press('Escape')
  await expect(page.getByRole('main', { name: 'Search results' })).toBeHidden()
})

test('the desktop app adds a Start at login setting; a browser does not', async ({ page }) => {
  await open(page, 'a0000001')
  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(page.getByRole('dialog', { name: 'Settings' }).getByRole('heading', { name: 'Desktop app' })).toHaveCount(0)

  // A stand-in for the app's command bridge records what the page asks.
  await page.addInitScript(() => {
    const calls: unknown[] = []
    let on = false
    Object.assign(window, {
      __calls: calls,
      __TAURI__: {
        core: {
          invoke: (cmd: string, args: { enabled?: boolean }) => {
            calls.push([cmd, args])
            if (cmd === 'autostart_set') on = args.enabled === true
            return Promise.resolve(cmd.startsWith('autostart') ? on : undefined)
          },
        },
      },
    })
  })
  await page.reload()
  await page.getByRole('button', { name: 'Settings' }).click()
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  const box = dialog.getByRole('checkbox', { name: 'Start at login, in the background' })
  await expect(box).not.toBeChecked()
  await box.check()
  await expect(box).toBeChecked()
  const calls = await page.evaluate(() => (window as unknown as { __calls: unknown[] }).__calls)
  expect(calls).toContainEqual(['autostart_set', { enabled: true }])
})
