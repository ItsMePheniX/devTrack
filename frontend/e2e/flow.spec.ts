import { expect, request, test, type Locator, type Page } from '@playwright/test'

// Where the agent calls the API directly, as a real agent would: the app
// under test when E2E_BASE_URL is set (Caddy forwards /api), else the pod
// from "make up" that the Vite dev server proxies to.
const API = process.env.E2E_BASE_URL ?? 'http://localhost:8080'

async function register(page: Page) {
  const email = `e2e-${Date.now()}-${Math.floor(Math.random() * 1e6)}@example.test`
  await page.goto('/register')
  await page.getByLabel('Full name').fill('E2E Dev')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password', { exact: true }).fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Create account' }).click()
  await expect(page).toHaveURL(/\/w\/[^/]+\/?$/)
}

async function createProject(page: Page, key: string, name: string) {
  await page.getByRole('button', { name: /New project/ }).click()
  await page.getByLabel('Key').fill(key)
  await page.getByLabel('Name').fill(name)
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: new RegExp(name) }).first().click()
  await expect(page.getByRole('region', { name: 'Todo column' })).toBeVisible()
}

async function createTask(page: Page, title: string, blockedBy?: string) {
  await page.keyboard.press('c')
  await page.getByLabel('Title').fill(title)
  if (blockedBy) await page.getByLabel('Blocked by').selectOption({ label: blockedBy })
  await page.getByRole('button', { name: 'Create task' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
}

// Real mouse drag in several steps: the pointer sensor needs 5 px of movement or a 200 ms hold.
async function drag(page: Page, from: Locator, stops: Locator[]) {
  const centre = async (l: Locator) => {
    const b = (await l.boundingBox())!
    return { x: b.x + b.width / 2, y: b.y + b.height / 2 }
  }
  const start = await centre(from)
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move(start.x + 10, start.y + 10, { steps: 5 })
  for (const stop of stops) {
    const p = await centre(stop)
    await page.mouse.move(p.x, p.y, { steps: 15 })
    await page.waitForTimeout(150)
  }
  return {
    release: () => page.mouse.up(),
  }
}

// Needs the API and Postgres running: `make up` from the repo root.
test('register, plan tasks, hand one to an agent and approve its work', async ({ page }) => {
  await register(page)
  await createProject(page, 'E2E', 'End to end')

  await createTask(page, 'Write tests')
  await expect(page.getByRole('button', { name: 'E2E-1 Write tests' })).toBeVisible()

  await createTask(page, 'Ship it', 'E2E-1 Write tests')
  await expect(page.getByText('blocked by E2E-1')).toBeVisible()

  // Keyboard move: focus the first card, move it to In progress.
  await page.keyboard.press('j')
  await page.keyboard.press('Shift+ArrowRight')
  const todo = page.getByRole('region', { name: 'Todo column' })
  const inProgress = page.getByRole('region', { name: 'In progress column' })
  const inReview = page.getByRole('region', { name: 'Review column' })
  await expect(inProgress.getByRole('button', { name: /E2E-1/ })).toBeVisible()

  // Mouse drag of a blocked card: the server refuses (409 task_blocked), so the card goes back to Todo.
  const blocked = todo.getByRole('button', { name: /E2E-2/ })
  const d = await drag(page, blocked, [inReview.locator('ul')])
  const patched = page.waitForResponse((r) => r.request().method() === 'PATCH' && r.url().includes('/api/v1/tasks/'))
  await d.release()
  expect((await patched).status()).toBe(409)
  await expect(page.getByText("E2E-2 has blockers that aren't done yet.")).toBeVisible()
  await expect(todo.getByRole('button', { name: /E2E-2/ })).toBeVisible()
  await expect(inReview.getByRole('button', { name: /E2E-2/ })).toHaveCount(0)

  // Create an agent and keep its key.
  await page.getByRole('button', { name: /Agents/ }).click()
  await page.getByLabel('Agent name').fill('e2e-bot')
  await page.getByRole('button', { name: 'Create agent' }).click()
  const apiKey = (await page.getByTestId('api-key').textContent())!.trim()
  expect(apiKey).toMatch(/^dta_/)

  // Hand E2E-1 to the agent with the keyboard.
  await page.getByRole('button', { name: /^Board/ }).click()
  await page.keyboard.press('j') // E2E-2 in Todo
  await page.keyboard.press('l') // E2E-1 in In progress
  await page.keyboard.press('a')
  await page.getByRole('combobox', { name: /^Agent/ }).selectOption({ label: 'e2e-bot' })
  await page.getByLabel('Rules').fill('Tests only.')
  await page.getByRole('button', { name: 'Hand off' }).click()
  await expect(page.getByText('E2E-1 handed to e2e-bot')).toBeVisible()
  await expect(page.getByText('agent working')).toBeVisible()

  // Play the agent through the API.
  const agent = await request.newContext({ baseURL: API, extraHTTPHeaders: { Authorization: `Bearer ${apiKey}` } })
  const claim = await agent.post('/api/v1/agent/jobs/claim')
  expect(claim.status()).toBe(200)
  const { job } = await claim.json()
  const result = await agent.post(`/api/v1/agent/jobs/${job.id}/result`, { data: { outcome: 'success', output: 'Wrote the tests' } })
  expect(result.ok()).toBe(true)

  // Approve it from the inbox (opening it refetches the awaiting-review lists).
  await page.getByRole('button', { name: /Reviews/ }).click()
  await expect(page.getByText('Wrote the tests')).toBeVisible()
  await page.keyboard.press('a')
  await expect(page.getByText('Approved E2E-1')).toBeVisible()
  await expect(page.getByText('Nothing to review')).toBeVisible()
})

test('mouse drag moves a card across columns and survives a reload; a cancelled agent drop changes nothing', async ({ page }) => {
  await register(page)
  await createProject(page, 'DND', 'Drag and drop')
  for (const title of ['First', 'Second', 'Third']) {
    await createTask(page, title)
    await expect(page.getByRole('button', { name: new RegExp(`DND-\\d ${title}`) })).toBeVisible()
  }
  const todo = page.getByRole('region', { name: 'Todo column' })
  const inReview = page.getByRole('region', { name: 'Review column' })

  // (a) Unblocked card dragged from Todo into In review stays there after a reload.
  const d1 = await drag(page, todo.getByRole('button', { name: /DND-2/ }), [inReview.locator('ul')])
  const saved = page.waitForResponse((r) => r.request().method() === 'PATCH' && r.url().includes('/api/v1/tasks/'))
  await d1.release()
  expect((await saved).status()).toBe(200)
  await expect(inReview.getByRole('button', { name: /DND-2/ })).toBeVisible()
  await expect(todo.getByRole('button', { name: /DND-2/ })).toHaveCount(0)
  await page.reload()
  await expect(inReview.getByRole('button', { name: /DND-2/ })).toBeVisible()
  await expect(todo.getByRole('button', { name: /DND-2/ })).toHaveCount(0)

  // (b) Drag DND-3 over its neighbour DND-1, onto the agent zone, then cancel the hand-off.
  const order = () => todo.getByRole('listitem').getByRole('button').evaluateAll((els) => els.map((e) => e.getAttribute('aria-label')))
  const before = await order()
  expect(before).toEqual(['DND-1 First', 'DND-3 Third'])
  const zone = page.getByText(/Drop a card here to hand it to an agent/)
  const d2 = await drag(page, todo.getByRole('button', { name: /DND-3/ }), [todo.getByRole('button', { name: /DND-1/ }), zone])
  await d2.release()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect.poll(order).toEqual(before)
  await expect(inReview.getByRole('button', { name: /DND-2/ })).toBeVisible()
})
