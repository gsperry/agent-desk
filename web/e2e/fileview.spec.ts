import { appendFileSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { port, token } from '../playwright.config'

const base = `http://127.0.0.1:${String(port)}`
const repo = join(import.meta.dirname, '..', '.e2e-fixtures', 'repo')

test('a Markdown file opens formatted over the conversation and follows links', async ({ page }) => {
  await page.goto(`${base}/s/a0000011#t=${token}`)
  const main = page.getByRole('main')
  await main.getByRole('button', { name: 'docs/guide.md', exact: true }).click()
  const viewer = page.getByRole('region', { name: 'File docs/guide.md' })
  await expect(viewer.getByRole('heading', { name: 'Review guide', level: 1 })).toBeVisible()
  await expect(viewer.locator('table')).toContainText('reviewer')
  await expect(viewer).toContainText('first, then the checklist. A second line')
  await expect(viewer).toContainText('[image: diagram]')
  await expect(viewer.getByRole('checkbox')).toHaveCount(2)
  // The composer stays usable under the viewer.
  await expect(page.getByRole('textbox', { name: 'Reply to reviewer' })).toBeVisible()

  await viewer.getByRole('radio', { name: 'Source' }).click()
  await expect(viewer.locator('.file-code .line').first()).toHaveText('# Review guide')
  await viewer.getByRole('radio', { name: 'Formatted' }).click()

  await viewer.getByRole('link', { name: 'notes' }).click()
  const notes = page.getByRole('region', { name: 'File notes.md' })
  await expect(notes.locator('.markdown')).toHaveText('one TWO three four')
  await notes.getByRole('button', { name: '‹ Back' }).click()
  await expect(page.getByRole('region', { name: 'File docs/guide.md' }).getByRole('heading', { name: 'Review guide' })).toBeVisible()

  await page.getByRole('button', { name: 'Close the file' }).click()
  await expect(page.locator('.file-view')).toHaveCount(0)
  await expect(main.locator('.card.user').filter({ hasText: 'Update the notes.' })).toBeVisible()
})

test('Markdown links to files open in the viewer, and web links in the browser', async ({ page }) => {
  const transcript = join(repo, '..', 'claude', 'projects', '-fixture-repo', 'dddddddd-dddd-4ddd-8ddd-dddddddddddd.jsonl')
  const id = `links-${String(Date.now())}`
  const text = `See the [whole guide](${join(repo, 'docs', 'guide.md')}), the [second line](notes.md#L2) or the [change request](https://example.com/pull/1).`
  appendFileSync(
    transcript,
    `${JSON.stringify({ type: 'assistant', uuid: id, timestamp: new Date().toISOString(), message: { id: `msg_${id}`, role: 'assistant', content: [{ type: 'text', text }] } })}\n`,
  )
  await page.goto(`${base}/s/a0000011#t=${token}`)
  const main = page.getByRole('main')
  await expect(main.getByRole('link', { name: 'change request' }).last()).toHaveAttribute('href', 'https://example.com/pull/1')
  await main.getByRole('button', { name: 'whole guide' }).last().click()
  await expect(page.locator('.file-view').getByRole('heading', { name: 'Review guide', level: 1 })).toBeVisible()
  await expect(page).toHaveURL(/\/s\/a0000011$/)
  await page.getByRole('button', { name: 'Close the file' }).click()
  if (process.env.LINKS_SHOT) await page.screenshot({ path: process.env.LINKS_SHOT })
  await main.getByRole('button', { name: 'second line' }).last().click()
  await expect(page.locator('.file-view .line.target')).toHaveText('TWO')
})

test('a linked line is marked, and the viewer keeps up with edits', async ({ page }) => {
  await page.goto(`${base}/s/a0000011#t=${token}`)
  await page.getByRole('main').getByRole('button', { name: 'notes.md:2', exact: true }).click()
  const viewer = page.getByRole('region', { name: 'File notes.md' })
  await expect(viewer.locator('.line.target')).toHaveText('TWO')
  await expect(viewer.locator('.file-code .line')).toHaveCount(4)
  writeFileSync(join(repo, 'notes.md'), 'one\nTWO\nthree\nfour\nfive\n')
  await expect(viewer.locator('.file-code .line')).toHaveCount(5, { timeout: 6000 })
  await expect(viewer.locator('.line.target')).toHaveText('TWO')
  writeFileSync(join(repo, 'notes.md'), 'one\nTWO\nthree\nfour\n')
})

test('binary files are refused', async ({ page }) => {
  writeFileSync(join(repo, 'blob.bin'), Buffer.from([0, 1, 2, 3]))
  const res = await page.request.get(`${base}/api/sessions/a0000011/file?path=blob.bin`, { headers: { Authorization: `Bearer ${token}` } })
  // The Changes view reads the same repository.
  rmSync(join(repo, 'blob.bin'))
  expect(res.status()).toBe(409)
  expect(((await res.json()) as { reason: string }).reason).toBe('binary')
})

test('screenshot of the viewer', async ({ page }) => {
  await page.goto(`${base}/s/a0000011#t=${token}`)
  await page.getByRole('main').getByRole('button', { name: 'docs/guide.md', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Review guide', level: 1 })).toBeVisible()
  await page.screenshot({ path: join(import.meta.dirname, '..', 'test-results', 'file-view.png') })
  await page.getByRole('radio', { name: 'Source' }).click()
  await expect(page.locator('.file-code .shiki:not(.plain)')).toBeVisible()
  await page.screenshot({ path: join(import.meta.dirname, '..', 'test-results', 'file-view-source.png') })
})
