import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createRenderer, ssrContextKey, type App, type Component } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { session } from '../session'
import type { Session, TimeEntry } from '../types'
import type { TimeForm } from '../time'
import WeekPage from './WeekPage.vue'

// The page runs as it is, with a stand-in for the API, but draws nothing.

interface Page {
  from: string
  personId: number
  form: TimeForm
  entries: TimeEntry[] | null
  known: boolean
  total: number
  again: TimeEntry[]
  edit: (e: TimeEntry) => void
  save: () => Promise<unknown>
}
const me = 1
const sam = 2
const thisWeek = { week: '2026-03-09' }
const nextWeek = { week: '2026-03-16' }
const samsWeek = { ...thisWeek, person: sam }

const entry = (id: number, userId: number, workedOn: string): TimeEntry => ({
  id, userId, userName: '', projectId: 7, projectName: 'Website', clientId: 3, clientName: 'Harbour', agreementName: 'Support',
  workedOn, countsIn: workedOn.slice(0, 7), minutes: 120, description: 'Work', billable: true, locked: false,
})
const project = (id: number) => ({ id, name: 'Website', clientId: 3, clientName: 'Harbour', agreementId: 4, agreementName: 'Support', active: true, memberIds: [me] })

let logged: TimeEntry[]
let app: App | undefined
/** Saving waits for this. */
let saving: Promise<void> | undefined
/** So does loading time, which may then fail. */
let loading: Promise<void> | undefined
async function answer(address: string, method: string) {
  const url = new URL(address, 'http://localhost')
  const asked = (name: string) => url.searchParams.get(name)!
  if (method !== 'GET') return void (await saving)
  if (url.pathname === '/api/time') await loading
  if (url.pathname === '/api/time') return structuredClone(logged.filter((e) => e.userId === Number(asked('user')) && e.workedOn >= asked('from') && e.workedOn <= asked('to')))
  if (url.pathname === '/api/projects') return [project(7), project(8)]
  return url.pathname === '/api/people' ? { users: [] } : []
}

const settled = async () => {
  for (let i = 0; i < 200; i++) await null // nothing here takes longer than a few promises
}
const node = () => ({})
const nothing = () => {}
const { createApp } = createRenderer<object, object>({
  insert: nothing, remove: nothing, setText: nothing, setElementText: nothing, patchProp: nothing,
  createElement: node, createText: node, createComment: node, parentNode: () => null, nextSibling: () => null,
})
async function open(query: Record<string, string | number>) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/week', component: {} }] })
  const go = async (query: Record<string, string | number>) => {
    await router.push({ path: '/week', query })
    await settled()
  }
  await go(query)
  app = createApp({ ...(WeekPage as Component), render: () => null } as Component)
  app.use(router).provide(ssrContextKey, {})
  const page = (app.mount({}).$ as unknown as { setupState: Page }).setupState
  await settled()
  const edit = (id: number) => page.edit(page.entries!.find((e) => e.id === id)!)
  return { page, form: page.form, go, edit }
}

const shown = () => toast.getToasts() as { id: number; title: string; action?: { onClick: () => void } }[]
const offers = () => shown().filter((t) => t.action)
async function undo() {
  const { id, action } = offers().at(-1)!
  toast.dismiss(id)
  action!.onClick()
  await settled()
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout'] }) // what moves the focus, as there is no document
  vi.stubGlobal('requestAnimationFrame', (run: () => void) => run())
  vi.stubGlobal('fetch', async (address: string, { method }: { method: string }) => {
    const data = await answer(address, method)
    return { ok: true, status: 200, json: async () => data }
  })
  logged = [entry(1, me, '2026-03-10'), entry(2, me, '2026-03-11'), entry(5, sam, '2026-03-10')]
  saving = loading = undefined
  session.value = {
    user: { id: me, scopes: ['work', 'clients', 'billing'] },
    time: { approval: false, expected: false, timer: false, calendar: false, approver: false },
  } as unknown as Session
})
afterEach(() => {
  app?.unmount()
  app = undefined
  for (const { id } of shown()) toast.dismiss(id)
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('new time can be put back after changing the week, on its own day', async () => {
  const { page, form, go } = await open(thisWeek)
  Object.assign(form, { time: '1:30', description: 'Typed', date: '2026-03-12', projectId: 8 })
  await go(nextWeek)
  expect(form).toMatchObject({ time: '', description: '', date: '2026-03-16' })
  expect(offers()).toHaveLength(1)
  await undo()
  expect(page.from).toBe('2026-03-09')
  expect(form).toMatchObject({ id: 0, time: '1:30', description: 'Typed', date: '2026-03-12', projectId: 8 })
  expect(offers()).toHaveLength(0)
})

test('new time goes back to the person who typed it', async () => {
  const { page, form, go } = await open(thisWeek)
  Object.assign(form, { time: '1:30', description: 'Typed' })
  await go(samsWeek)
  expect(form.time).toBe('')
  await undo()
  expect(page.personId).toBe(me)
  expect(form).toMatchObject({ id: 0, time: '1:30', description: 'Typed' })
})

test("a change to somebody's entry goes back to them, and its day is not kept for other time", async () => {
  const { page, form, go, edit } = await open(samsWeek)
  edit(5)
  form.date = '2026-03-13'
  await go(thisWeek)
  expect(form).toMatchObject({ id: 0, date: '2026-03-09' })
  await undo()
  expect(page.personId).toBe(sam)
  expect(form).toMatchObject({ id: 5, date: '2026-03-13' })
})

test('changing the week and the person together offers one Undo, for both', async () => {
  const { page, form, go, edit } = await open(samsWeek)
  edit(5)
  form.description = 'Typed'
  await go(nextWeek)
  expect(offers()).toHaveLength(1)
  await undo()
  expect([page.from, page.personId, form.id, form.description]).toEqual(['2026-03-09', sam, 5, 'Typed'])
})

test('an Undo from before the person changed goes back too', async () => {
  const { page, form, go, edit } = await open(thisWeek)
  edit(1)
  form.billable = false
  edit(2)
  await go(samsWeek)
  await undo()
  expect([page.personId, form.id, form.billable]).toEqual([me, 1, false])
})

test('nothing is offered for a form that is unchanged, or was just saved', async () => {
  const { page, form, go, edit } = await open(thisWeek)
  await go(nextWeek)
  await go(samsWeek)
  await go(thisWeek)
  edit(1)
  edit(2)
  await go(nextWeek)
  Object.assign(form, { time: '1', description: 'Typed' })
  await page.save()
  await go(thisWeek)
  expect(offers()).toHaveLength(0)
})

test.each([
  ['locked', () => void (logged[0]!.locked = true), 'March is closed, so your changes to that time cannot be put back.'],
  ['deleted', () => void logged.shift(), 'That time was deleted or moved, so your changes to it cannot be put back.'],
])('an entry that was %s meanwhile is not put back', async (_, change, problem) => {
  const { page, form, go, edit } = await open(thisWeek)
  edit(1)
  form.description = 'Typed'
  await go(nextWeek)
  change()
  await undo()
  expect(shown().map((t) => t.title)).toEqual([problem])
  expect([page.from, form.id, form.description]).toEqual(['2026-03-16', 0, ''])
})

test('time that is saved after all is not offered back, and what was typed next stays', async () => {
  const { page, form, go } = await open(thisWeek)
  let saved = () => {}
  saving = new Promise((done) => (saved = done))
  Object.assign(form, { time: '1', description: 'Typed' })
  const done = page.save()
  await go(nextWeek)
  Object.assign(form, { time: '2', description: 'Next' })
  saved()
  await done
  expect(offers()).toHaveLength(0)
  expect(form).toMatchObject({ time: '2', description: 'Next' })
})

const ids = (page: Page) => page.entries?.map((e) => e.id)

test("nobody's time is shown for somebody else while theirs loads", async () => {
  logged[2]!.projectId = 8
  const { page, form, go } = await open(samsWeek)
  expect([ids(page), page.known, page.total, form.projectId]).toEqual([[5], true, 120, 8])
  let arrive = () => {}
  loading = new Promise((done) => (arrive = done))
  await go(thisWeek)
  expect([ids(page), page.known, page.total, page.again]).toEqual([undefined, false, 0, []])
  expect(form.projectId).toBe(0)
  arrive()
  await settled()
  expect([ids(page), page.known, page.total]).toEqual([[1, 2], true, 240])
  expect(form.projectId).toBe(7)
})

test("nor if theirs cannot be loaded, and the first person's is there again after going back", async () => {
  const { page, go } = await open(thisWeek)
  loading = Promise.reject(new Error('No connection'))
  loading.catch(() => {}) // the page handles it, a moment later
  await go(samsWeek)
  expect([ids(page), page.known, page.total]).toEqual([undefined, false, 0])
  await go(thisWeek)
  expect([ids(page), page.known]).toEqual([[1, 2], true])
})

test('the total of a week is not known until its time arrives, unless it was loaded with a later one', async () => {
  const { page, go } = await open(thisWeek)
  let arrive = () => {}
  loading = new Promise((done) => (arrive = done))
  await go(nextWeek)
  expect(page.known).toBe(false)
  arrive()
  await settled()
  expect([page.known, page.total]).toEqual([true, 0])
  loading = new Promise(() => {})
  await go(thisWeek)
  expect([page.known, page.total]).toEqual([true, 240])
})

test('no Undo is left after leaving the page', async () => {
  const { form, go } = await open(thisWeek)
  Object.assign(form, { time: '1', description: 'Typed' })
  await go(nextWeek)
  app!.unmount()
  app = undefined
  expect(offers()).toHaveLength(0)
})
