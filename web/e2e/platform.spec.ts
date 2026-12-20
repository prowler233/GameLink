import { expect, test, type BrowserContext, type Page } from '@playwright/test'
import { mkdir } from 'node:fs/promises'

const password = 'e2e-strong-password-123'
async function register(page: Page, suffix: string) {
  await page.goto('/')
  await page.getByRole('button', { name: '登录 / 注册' }).click()
  await page.getByRole('button', { name: '免费注册', exact: true }).click()
  await page.getByRole('textbox', { name: '玩家名称' }).fill(`e2e_${suffix}`)
  await page.getByRole('textbox', { name: '邮箱地址' }).fill(`e2e_${suffix}@example.test`)
  await page.getByLabel('密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: '创建账号', exact: true }).click()
  await expect(page.getByRole('dialog', { name: '注册账号' })).toBeHidden()
  await expect(page.getByText('实时连接正常', { exact: true })).toBeVisible()
}
async function currentRoom(context: BrowserContext) {
  const response = await context.request.get('/api/v1/auth/me')
  expect(response.ok()).toBeTruthy()
  return (await response.json()).user.current_room_id as string
}

test('public lobby, navigation, responsive layout, and real empty state', async ({ page }) => {
  const errors: string[] = []; page.on('pageerror', e => errors.push(e.message))
  await page.goto('/')
  await expect(page.getByRole('heading', { level: 1 })).toContainText('组队大厅')
  await expect(page.locator('.game-card')).toHaveCount(3)
  await page.getByRole('button', { name: '智能匹配', exact: true }).click()
  await expect(page.getByRole('button', { name: '开始匹配', exact: true })).toBeVisible()
  await page.getByRole('button', { name: '积分排行榜', exact: true }).click()
  await expect(page.getByRole('heading', { level: 1 })).toContainText('每一份默契')
  await page.getByRole('button', { name: '组队大厅', exact: true }).click()
  await mkdir('../docs/screenshots', { recursive: true })
  await page.screenshot({ path: '../docs/screenshots/lobby-desktop.png', fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.getByRole('button', { name: '组队大厅', exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy()
  await page.screenshot({ path: '../docs/screenshots/lobby-mobile.png', fullPage: true })
  expect(errors).toEqual([])
})

test('two browsers create/join a room, exchange durable chat, reload and prepare', async ({ browser }) => {
  const a = await browser.newContext(), b = await browser.newContext()
  const pa = await a.newPage(), pb = await b.newPage()
  const stamp = Date.now().toString(36)
  try {
    await register(pa, `a${stamp}`); await register(pb, `b${stamp}`)
    await pa.getByRole('button', { name: '创建房间', exact: true }).first().click()
    await pa.getByRole('textbox', { name: '房间名称' }).fill(`默契小队 ${stamp}`)
    await pa.getByRole('spinbutton', { name: '小队人数' }).fill('2')
    await pa.getByRole('button', { name: '创建我的小队', exact: true }).click()
    await expect(pa.getByRole('dialog', { name: '组队房间' })).toBeVisible()
    const roomID = await currentRoom(a)
    expect(roomID).toBeTruthy()
    await pb.goto(`/?room=${roomID}`)
    await pb.getByRole('button', { name: '加入小队', exact: true }).click()
    await expect(pb.getByRole('button', { name: '我准备好了', exact: true })).toBeVisible()
    await pa.getByRole('textbox', { name: '聊天消息' }).fill('你好，一起快乐组队！')
    await pa.getByRole('button', { name: '发送消息', exact: true }).click()
    await expect(pb.locator('.chat-message').getByText('你好，一起快乐组队！', { exact: true })).toBeVisible()
    await pb.reload()
    await expect(pb.locator('.chat-message').getByText('你好，一起快乐组队！', { exact: true })).toBeVisible()
    await pb.getByRole('textbox', { name: '聊天消息' }).fill('收到，默契已连接。')
    await pb.getByRole('button', { name: '发送消息', exact: true }).click()
    await expect(pa.locator('.chat-message').getByText('收到，默契已连接。', { exact: true })).toBeVisible()
    await pa.getByRole('button', { name: '我准备好了', exact: true }).click()
    await pb.getByRole('button', { name: '我准备好了', exact: true }).click()
    await expect(pa.getByRole('button', { name: '开始对局', exact: true })).toBeEnabled()
    await pa.screenshot({ path: '../docs/screenshots/room-chat.png', fullPage: true })
    // Close while open so smoke users do not leave occupied rooms behind.
    await pa.getByRole('button', { name: '关闭房间', exact: true }).click()
    await pa.getByRole('button', { name: '确认关闭', exact: true }).click()
    await expect(pa.getByText('房间已关闭', { exact: true })).toBeVisible()
  } finally { await a.close(); await b.close() }
})

test('durable queue can be canceled through the UI', async ({ page }) => {
  await register(page, `q${Date.now().toString(36)}`)
  await page.getByRole('button', { name: '智能匹配', exact: true }).click()
  await page.getByRole('button', { name: '开始匹配', exact: true }).click()
  await expect(page.getByRole('heading', { name: '正在连接同频队友…', exact: true })).toBeVisible()
  await page.screenshot({ path: '../docs/screenshots/matchmaking.png', fullPage: true })
  await page.getByRole('button', { name: '取消匹配', exact: true }).click()
  await expect(page.getByRole('button', { name: '开始匹配', exact: true })).toBeVisible()
  const response = await page.request.get('/api/v1/matchmaking/tickets/current')
  expect((await response.json()).ticket.status).toBe('canceled')
})
