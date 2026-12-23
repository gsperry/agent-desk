import { appendFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { port, token } from '../playwright.config'

const transcript = join(
  import.meta.dirname, '..', '.e2e-fixtures', 'claude', 'projects', '-fixture-repo', 'dddddddd-dddd-4ddd-8ddd-dddddddddddd.jsonl',
)

test('a decision shown beside the chat is answered from the reply box', async ({ page }) => {
  await page.goto(`http://127.0.0.1:${String(port)}/s/a0000011#t=${token}`)
  const card = page.getByRole('region', { name: 'Your decision' })
  const box = page.getByRole('textbox', { name: /Reply to/ })
  await expect(box).toBeVisible()
  await expect(card).toHaveCount(0)

  const id = `toolu_decision_${String(Date.now())}`
  const records = [
    {
      type: 'assistant', uuid: `${id}-a`, timestamp: new Date().toISOString(),
      message: {
        id: `msg_${id}`, role: 'assistant',
        content: [{
          type: 'tool_use', id, name: 'mcp__pane__show_decision',
          input: {
            question: 'Should the garden gate be green or blue?',
            background: 'The old paint is peeling. The fence beside it is **green**, and both paints cost the same.',
            options: [
              { label: 'Paint it green', effect: 'It matches the fence.' },
              { label: 'Paint it blue', effect: 'It stands out from the fence.' },
              { label: 'Leave it bare', effect: 'No work now, but the wood weathers.' },
            ],
            recommended: 1,
            why: 'It needs no other change.',
          },
        }],
      },
    },
    {
      type: 'user', uuid: `${id}-r`, timestamp: new Date().toISOString(),
      message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: id, content: 'Shown beside the chat.' }] },
    },
  ]
  appendFileSync(transcript, records.map((r) => `${JSON.stringify(r)}\n`).join(''))

  await expect(card).toContainText('Paint it green (recommended)')
  await expect(card).toContainText('Why A: It needs no other change.')
  if (process.env.DECISION_SHOT) await page.screenshot({ path: process.env.DECISION_SHOT })

  // Asking first keeps the decision up.
  await box.fill('How much paint?')
  await box.press('Enter')
  await expect(page.locator('.card.user').filter({ hasText: 'How much paint?' })).toBeVisible()
  await expect(card).toBeVisible()

  // Choosing fills the reply, and choosing again replaces the choice.
  await box.fill('Start on Saturday.')
  await card.getByRole('button', { name: /Paint it green/ }).click()
  await card.getByRole('button', { name: /Paint it blue/ }).click()
  const answer = 'My decision: B. Paint it blue (Should the garden gate be green or blue?)'
  await expect(box).toHaveValue(`Start on Saturday.\n${answer}`)
  await expect(card).toBeVisible()
  await box.press('Enter')
  await expect(page.locator('.card.user').filter({ hasText: answer })).toBeVisible()
  await expect(card).toHaveCount(0)
})
