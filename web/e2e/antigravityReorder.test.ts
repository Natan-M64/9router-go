/**
 * The provider page's up/down chevrons reorder the provider pool. The page
 * renders a tab-filtered list, so the row above a visible entry can belong to
 * another tab: clicking "down" must move the row the operator sees, not the
 * pool neighbour hidden behind the filter.
 *
 * The seed puts one connection in the error tab above three active rows. The
 * old client indexed the unfiltered pool with the filtered index, which
 * reordered the hidden row and left the visible list identical — the exact
 * symptom this test pins.
 */

import { afterAll, beforeAll, describe, expect, test } from 'bun:test'
import type { Page } from '@playwright/test'

import { startDashboard, type Dashboard } from './harness'

const PORT = 20471
const SLOW = 60_000

let app: Dashboard
let page: Page

beforeAll(async () => {
  app = await startDashboard(PORT)
  page = app.page
}, SLOW)

afterAll(async () => {
  await app.stop()
})

interface Seeded {
  id: string
}

async function seed(name: string, priority: number, testStatus?: string): Promise<Seeded> {
  const res = await page.request.post(`${app.baseURL}/api/connections`, {
    data: {
      provider: 'antigravity',
      name,
      authType: 'oauth',
      isActive: 1,
      priority,
      testStatus,
      data: { apiKey: 'e2e', accessToken: 'e2e', email: `${name}@example.com`, projectId: 'e2e' },
    },
  })
  expect(res.ok()).toBe(true)
  return (await res.json()) as Seeded
}

/** The rendered row ids, in DOM order — only rows that pass the tab filter. */
function renderedOrder(): Promise<string[]> {
  return page.$$eval('[data-connection-id]', (els) =>
    els.map((el) => el.getAttribute('data-connection-id') ?? ''),
  )
}

describe('antigravity connection reorder', () => {
  test(
    'moves the clicked row when a hidden row sits above it',
    async () => {
      const hidden = await seed('e2e-order-hidden', 1, 'error')
      const first = await seed('e2e-order-b', 2)
      const second = await seed('e2e-order-c', 3)
      const third = await seed('e2e-order-d', 4)

      await page.goto(`${app.baseURL}/dashboard/providers/antigravity`)
      await page.locator(`[data-connection-id="${first.id}"]`).waitFor({ timeout: 10_000 })

      expect(await renderedOrder()).toEqual([first.id, second.id, third.id])
      expect(await renderedOrder()).not.toContain(hidden.id)

      const reorder = page.waitForResponse(
        (res) => res.url().includes('/reorder') && res.request().method() === 'POST' && res.status() === 200,
      )
      await page.locator(`[data-connection-id="${first.id}"] button[title="Move down"]`).click()
      await reorder

      await page.waitForFunction(
        ([a, b]) => {
          const ids = Array.from(document.querySelectorAll('[data-connection-id]')).map((el) =>
            el.getAttribute('data-connection-id'),
          )
          return ids[0] === b && ids[1] === a
        },
        [first.id, second.id],
        { timeout: 10_000 },
      )

      expect(await renderedOrder()).toEqual([second.id, first.id, third.id])
    },
    SLOW,
  )
})
