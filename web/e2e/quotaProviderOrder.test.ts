/**
 * Ordering provider sections on Quota Tracker (`AGENTS.md` §6.H).
 *
 * The unit tests cover `orderProviderGroups` in isolation; this suite pins
 * the real DOM controls (arrow buttons, boundary disabled state, and reload
 * persistence via localStorage) against a running gateway.
 */
import { afterAll, beforeAll, describe, expect, test } from 'bun:test'
import type { Page } from '@playwright/test'

import { startDashboard, type Dashboard } from './harness'

const PORT = 20557
const SLOW = 30_000

let app: Dashboard
let page: Page

async function seed(page: Page, baseURL: string, provider: string, name: string): Promise<void> {
  const res = await page.request.post(`${baseURL}/api/connections`, {
    data: { provider, authType: 'oauth', name, providerSpecificData: { authMethod: 'oauth' } },
  })
  if (!res.ok()) throw new Error(`seed ${provider}: ${res.status()} ${await res.text()}`)
}

async function sectionTitles(): Promise<string[]> {
  return page
    .locator('section button[aria-expanded] span.truncate')
    .evaluateAll((els) => els.map((el) => (el.textContent ?? '').trim()))
}

beforeAll(async () => {
  app = await startDashboard(PORT)
  page = app.page
  await seed(page, app.baseURL, 'codex', 'e2e-order-codex')
  await seed(page, app.baseURL, 'antigravity', 'e2e-order-antigravity')

  await page.route('**/api/usage/*', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ quotas: {} }) }),
  )
  await page.goto(`${app.baseURL}/dashboard/quota`)
  await page.locator('section button[aria-expanded]').nth(1).waitFor({ timeout: SLOW })
}, SLOW)

afterAll(async () => {
  await app.stop()
})

describe('quota provider section ordering', () => {
  test('reorders sections with arrow buttons and persists across reload', async () => {
    const initial = await sectionTitles()
    expect(initial.length).toBe(2)
    const [first, second] = initial

    const firstUp = page.getByRole('button', { name: `Move ${first} up` })
    const firstDown = page.getByRole('button', { name: `Move ${first} down` })
    const secondDown = page.getByRole('button', { name: `Move ${second} down` })

    expect(await firstUp.isDisabled()).toBe(true)
    expect(await secondDown.isDisabled()).toBe(true)

    await firstDown.click()
    expect(await sectionTitles()).toEqual([second, first])

    await page.reload()
    await page.locator('section button[aria-expanded]').nth(1).waitFor({ timeout: SLOW })
    expect(await sectionTitles()).toEqual([second, first])

    // Moving the new second section back up restores the original order.
    await page.getByRole('button', { name: `Move ${first} up` }).click()
    expect(await sectionTitles()).toEqual([first, second])
  }, SLOW)

  test('retains an off-page provider rank when reordering visible sections', async () => {
    await seed(page, app.baseURL, 'gemini-cli', 'e2e-order-gemini')
    await page.reload()
    await page.locator('section button[aria-expanded]').nth(2).waitFor({ timeout: SLOW })

    const providers = await page.locator('section [data-provider]').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-provider')!),
    )
    expect(new Set(providers).size).toBe(3)

    const size = page.getByLabel('Custom accounts per page')
    await size.fill('2')
    await size.press('Enter')
    await page.getByText('Page 1 / 2', { exact: true }).waitFor({ timeout: SLOW })
    const visible = await page.locator('section [data-provider]').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-provider')!),
    )
    expect(visible.length).toBe(2)
    const hidden = providers.find((id) => !visible.includes(id))!
    expect(hidden).toBeDefined()

    // Seed an order with the off-page provider between the two visible ones.
    await page.evaluate((order) => localStorage.setItem('quotaProviderOrder', JSON.stringify(order)),
      [visible[0], hidden, visible[1]])
    await page.reload()
    // Reload restores the default page size; apply the same page boundary again.
    await page.locator('section button[aria-expanded]').nth(2).waitFor({ timeout: SLOW })
    await page.getByLabel('Custom accounts per page').fill('2')
    await page.getByLabel('Custom accounts per page').press('Enter')
    await page.getByText('Page 1 / 2', { exact: true }).waitFor({ timeout: SLOW })
    const titles = await sectionTitles()
    expect(titles.length).toBe(2)
    await page.getByRole('button', { name: `Move ${titles[0]} down` }).click()

    const expected = [visible[1], hidden, visible[0]]
    expect(await page.evaluate(() => JSON.parse(localStorage.getItem('quotaProviderOrder') ?? '[]'))).toEqual(expected)
    await page.reload()
    await page.locator('section button[aria-expanded]').nth(2).waitFor({ timeout: SLOW })
    expect(await page.locator('section [data-provider]').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-provider')),
    )).toEqual(expected)
  }, SLOW)
})
