import { afterAll, beforeAll, expect, test } from 'bun:test'
import { startDashboard, type Dashboard } from './harness'

let app: Dashboard
beforeAll(async () => { app = await startDashboard(20471) }, 60_000)
afterAll(async () => { if (app) await app.stop() })

test('reorders visible neighbours across a hidden connection', async () => {
  async function seed(name: string, priority: number, testStatus?: string): Promise<string> {
    const response = await app.page.request.post(`${app.baseURL}/api/connections`, {
      data: {
        provider: 'antigravity', name, priority, testStatus, authType: 'oauth', isActive: 1,
        data: { accessToken: 'e2e', email: `${name}@example.com`, projectId: 'e2e' },
      },
    })
    expect(response.ok()).toBe(true)
    return ((await response.json()) as { id: string }).id
  }
  const first = await seed('filtered-first', 1)
  await seed('filtered-hidden', 2, 'error')
  const second = await seed('filtered-second', 3)
  await app.page.goto(`${app.baseURL}/dashboard/providers/antigravity`)
  const row = app.page.locator('div.group').filter({ hasText: 'filtered-first' })
  const secondRow = app.page.locator('div.group').filter({ hasText: 'filtered-second' })
  await row.waitFor({ timeout: 10_000 })
  expect(await row.getByTitle('Already first').isDisabled()).toBe(true)
  expect(await secondRow.getByTitle('Already last').isDisabled()).toBe(true)
  expect(await app.page.getByText('filtered-hidden', { exact: true }).count()).toBe(0)
  let releaseRefresh!: () => void
  const refreshGate = new Promise<void>((resolve) => { releaseRefresh = resolve })
  await app.page.route('**/api/connections', async (route) => {
    if (route.request().method() === 'GET') await refreshGate
    await route.continue()
  }, { times: 1 })
  const refresh = app.page.waitForRequest((req) => req.url().endsWith('/api/connections') && req.method() === 'GET', { timeout: 10_000 })
  const reorder = app.page.waitForRequest((req) => req.url().endsWith(`/connections/${first}/reorder`) && req.method() === 'POST', { timeout: 10_000 })
  await row.getByTitle('Move down').click()
  expect((await reorder).postDataJSON()).toEqual({ direction: 'down', targetId: second })
  try {
    await refresh
    expect(await row.getByTitle('Move down').isDisabled()).toBe(true)
  } finally {
    releaseRefresh()
  }
  await app.page.waitForFunction(() => {
    const rows = Array.from(document.querySelectorAll('div.group'))
      .filter((el) => el.textContent?.includes('filtered-first') || el.textContent?.includes('filtered-second'))
    return rows.length === 2 && rows[0].textContent?.includes('filtered-second')
  }, undefined, { timeout: 10_000 })
  expect(await row.getByTitle('Already last').isDisabled()).toBe(true)
  const moveUp = app.page.waitForRequest((req) => req.url().endsWith(`/connections/${first}/reorder`) && req.method() === 'POST', { timeout: 10_000 })
  await row.getByTitle('Move up').click()
  expect((await moveUp).postDataJSON()).toEqual({ direction: 'up', targetId: second })
  await app.page.waitForFunction(() => {
    const rows = Array.from(document.querySelectorAll('div.group'))
      .filter((el) => el.textContent?.includes('filtered-first') || el.textContent?.includes('filtered-second'))
    return rows.length === 2 && rows[0].textContent?.includes('filtered-first')
  }, undefined, { timeout: 10_000 })
}, 60_000)
