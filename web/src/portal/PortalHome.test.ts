import { beforeEach, expect, test, vi } from 'vitest'
import { createSSRApp, h, ref } from 'vue'
import { renderToString } from 'vue/server-renderer'
import type * as Api from '../api'
import type { PortalTime } from '../types'
import PortalHome from './PortalHome.vue'

// January's hours are on the page, and February has been chosen.
const time = { data: ref<PortalTime | null>(null), shown: ref<string>(), old: ref(true), error: ref(''), reload: async () => {} }
vi.mock('../api', async (original) => ({
  ...(await original<typeof Api>()),
  useLoad: () => ({ data: ref({ clientName: 'Harbour', welcome: '', view: {}, months: [{ month: '2026-01', minutes: 90 }] }), error: ref(''), reload: async () => {} }),
  useChoice: () => time,
}))
beforeEach(() => {
  time.data.value = { totalMinutes: 90, projects: [{ name: 'Website', minutes: 90 }] }
  time.shown.value = '2026-01'
  time.error.value = ''
})
const draw = () => renderToString(createSSRApp(() => h(PortalHome, { api: '/portal', invoices: '/portal/invoices' })))

test('hours are named by their own month while another one loads', async () => {
  const html = await draw()
  expect(html).toContain('1:30 hours in January 2026')
  expect(html).toContain('Website')
  expect(html).toContain('aria-busy="true"')
})

test.each([['had been shown', true], ['had not', false]])('if a month fails and another %s, only the error and the choice are there', async (_, before) => {
  if (!before) time.data.value = null
  time.error.value = 'No connection.'
  const html = await draw()
  expect(html).toContain('No connection.')
  expect(html).toContain('aria-label="Month"')
  expect(html).not.toContain('1:30')
  expect(html).not.toContain('Website')
})
