import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { port, token } from '../playwright.config'

const base = `http://127.0.0.1:${String(port)}`
const snapshotPath = join(import.meta.dirname, '..', '.e2e-fixtures', 'snapshot.json')
let original = ''

test.beforeEach(() => {
  original = readFileSync(snapshotPath, 'utf8')
})

test.afterEach(() => {
  writeFileSync(snapshotPath, original)
})

async function open(page: Page, sessionId: string) {
  await page.goto(`${base}/s/${sessionId}#t=${token}`)
  await expect(page.getByRole('navigation', { name: 'Sessions' }).getByText('files-demo')).toBeVisible()
}

const nav = (page: Page) => page.getByRole('navigation', { name: 'Sessions' })

test('a new session starts from the form and opens', async ({ page }) => {
  await open(page, 'a0000001')
  await nav(page).getByRole('button', { name: 'New session', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  await expect(dialog.getByLabel('CLI')).toHaveValue('claude')
  await dialog.getByPlaceholder('/path/to/project').fill('relative/path')
  await expect(dialog.getByText('Use a full path')).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Start' })).toBeDisabled()
  await dialog.getByPlaceholder('/path/to/project').fill('/tmp')
  await dialog.getByPlaceholder('Left empty, the agent names it').fill('e2e-new')
  await expect(dialog.getByRole('button', { name: 'Start' })).toBeEnabled()
  // Enter in the first prompt starts it, as Start does; modifier+Enter adds a line.
  const prompt = dialog.getByLabel('First prompt')
  await prompt.fill('List the files.')
  await prompt.press('ControlOrMeta+Enter')
  await prompt.pressSequentially('Then stop.')
  await expect(prompt).toHaveValue('List the files.\nThen stop.')
  await prompt.press('Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('main').getByRole('heading', { name: 'e2e-new' })).toBeVisible()
  await expect(nav(page).getByText('e2e-new')).toBeVisible()
})

test('the + on a group prefills it', async ({ page }) => {
  await open(page, 'a0000001')
  await nav(page).getByRole('heading', { name: 'lab' }).hover()
  await nav(page).getByRole('button', { name: 'New session in lab' }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  await expect(dialog.getByLabel('Group')).toHaveValue('lab')
})

test('stop asks first, then revive, archive and restore', async ({ page }) => {
  await open(page, 'a0000009')
  const main = page.getByRole('main')
  const actions = () => main.getByRole('button', { name: 'Session actions' }).click()
  await actions()
  await main.getByRole('menuitem', { name: 'Stop' }).click()
  const confirm = page.getByRole('dialog', { name: 'Stop files-demo?' })
  await confirm.getByRole('button', { name: 'Stop session' }).click()
  await expect(confirm).toBeHidden()
  await expect(main.locator('.status-chip')).toHaveText('dead')
  await main.getByRole('button', { name: 'Revive' }).click()
  await expect(main.locator('.status-chip')).toHaveText('idle')
  await actions()
  await main.getByRole('menuitem', { name: 'Archive' }).click()
  await expect(nav(page).getByText('files-demo')).toBeHidden()
  await actions()
  await main.getByRole('menuitem', { name: 'Restore' }).click()
  await expect(nav(page).getByText('files-demo')).toBeVisible()
})

test('a session moves to a group', async ({ page }) => {
  await open(page, 'a0000009')
  await page.getByRole('main').getByRole('button', { name: 'Session actions' }).click()
  await page.getByRole('combobox', { name: 'Move to group' }).selectOption('lab')
  const lab = nav(page).locator('.group').filter({ has: page.getByRole('heading', { name: 'lab' }) })
  await expect(lab.getByText('files-demo')).toBeVisible()
})

test('groups are created and deleted', async ({ page }) => {
  await open(page, 'a0000001')
  await nav(page).getByRole('button', { name: 'New group' }).click()
  const dialog = page.getByRole('dialog', { name: 'New group' })
  await dialog.getByPlaceholder('backend/api, with / for nesting').fill('e2e-group')
  await dialog.getByRole('button', { name: 'Create' }).click()
  await expect(dialog).toBeHidden()
  const heading = nav(page).getByRole('heading', { name: 'e2e-group' })
  await expect(heading).toBeVisible()
  await heading.hover()
  await nav(page).getByRole('button', { name: 'Delete group e2e-group' }).click()
  await page.getByRole('dialog', { name: 'Delete group e2e-group?' }).getByRole('button', { name: 'Delete group' }).click()
  await expect(heading).toBeHidden()
})

test('the directory starts at ~/ and offers the folders in what is typed', async ({ page }) => {
  await open(page, 'a0000001')
  await nav(page).getByRole('button', { name: 'New session', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  const dir = dialog.getByPlaceholder('/path/to/project')
  await expect(dir).toHaveValue('~/')
  const options = () => dialog.locator('datalist#directories option').evaluateAll((os) => os.map((o) => (o as HTMLOptionElement).value))
  // Fixture mode's home holds Projects and Documents; hidden folders and
  // files are left out.
  await expect.poll(options).toEqual(expect.arrayContaining(['~/Documents', '~/Projects']))
  await dir.fill('~/Projects/')
  await expect.poll(options).toEqual(expect.arrayContaining(['~/Projects/agent-desk', '~/Projects/api-server', '~/Projects/web-client']))
  await dir.fill('~/Projects/ag')
  await expect.poll(options).toEqual(expect.arrayContaining(['~/Projects/agent-desk']))
})

test('text fields keep what is typed: no autocorrect, capitalization or spell check', async ({ page }) => {
  const asTyped = async (field: ReturnType<Page['locator']>) => {
    await expect(field).toHaveAttribute('autocorrect', 'off')
    await expect(field).toHaveAttribute('autocapitalize', 'off')
    await expect(field).toHaveAttribute('spellcheck', 'false')
  }
  await open(page, 'a0000001')
  await asTyped(page.getByRole('textbox', { name: /Reply to/ }))
  await nav(page).getByRole('button', { name: 'New session', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  await dialog.getByRole('button', { name: /Model and effort/ }).click()
  for (const label of ['Model', 'Effort', 'First prompt']) await asTyped(dialog.getByLabel(label, { exact: true }))
  await asTyped(dialog.getByPlaceholder('/path/to/project'))
})
