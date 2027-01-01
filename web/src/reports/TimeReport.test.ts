import { expect, test } from 'vitest'
import { createSSRApp, h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import type { TimeReport as Report } from '../types'
import TimeReport from './TimeReport.vue'

const report: Report = {
  count: 2, totalMinutes: 90, billableMinutes: 90,
  before: { from: '2025-12-01', to: '2025-12-31', totalMinutes: 0, billableMinutes: 0 },
  trend: { unit: 'day', points: [] }, columns: [], entries: [],
  rows: [{ key: '7', name: 'Harbour', detail: '', count: 2, totalMinutes: 90, billableMinutes: 90 }],
}
const byClient = { group: 'client' as const, then: '', across: '' }
const draw = async (props: { old?: boolean; failed?: boolean }, count = 2) => {
  const html = await renderToString(createSSRApp(() => h(TimeReport, { report: { ...report, count }, ...byClient, chosen: { ...byClient, group: 'month' }, ...props })))
  return html.replace(/<!--.*?-->/gs, '') // the marks that Vue leaves around slots
}
/** The field to group by, as it is drawn. */
const field = (html: string) => html.match(/<button[^>]*aria-label="Group by".*?<\/button>/s)![0]

test('rows keep the grouping they were loaded with while another one loads', async () => {
  const html = await draw({ old: true })
  expect(html).toContain('Harbour')
  expect(html).toMatch(/<th[^>]*>Client<\/th>/)
  expect(html).toContain('aria-busy="true"')
  expect(field(html)).toContain('Month')
})

test('after an error there are no figures, but the grouping can be chosen again', async () => {
  const html = await draw({ old: true, failed: true })
  expect(html).not.toContain('Harbour')
  expect(html).not.toContain('1:30')
  expect(field(html)).toContain('Month')
})

test('an empty report is not shown for a choice that failed', async () => {
  expect(await draw({}, 0)).toContain('No time matches')
  expect(await draw({ old: true, failed: true }, 0)).not.toContain('No time matches')
})
