import { describe as suite, expect, test } from 'vitest'
import { bookLine, countOf, importBrief, importSpan, importSummary } from './connections'
import type { ImportPreview, InvoiceBook } from './types'

const preview = (p: Partial<ImportPreview>) => ({ new: 0, existing: 0, wrong: 0, minutes: 0, from: null, to: null, ...p }) as ImportPreview

test('what a file holds', () => {
  expect(importSummary(preview({ new: 126, existing: 4 }))).toBe('126 lines are new and 4 are already there.')
  expect(importSummary(preview({ new: 1 }))).toBe('1 line is new.')
  expect(importSummary(preview({ new: 1200, existing: 1, wrong: 34 }))).toBe('1,200 lines are new, 1 is already there and 34 have a problem.')
  expect(importSummary(preview({ wrong: 1 }))).toBe('1 line has a problem.')
  expect(importSummary(preview({}))).toBe('There is nothing in this file but its headings.')
  expect(importSpan(preview({ minutes: 90, from: '2026-03-01', to: '2026-03-31' }))).toBe('1 hour 30 minutes, from 1 March 2026 to 31 March 2026.')
  expect(importSpan(preview({}))).toBe('')
  expect([countOf('time', 1), countOf('clients', 2), countOf('projects', 1)]).toEqual(['1 line of time', '2 clients', '1 project'])
})

test('a line on a phone', () => {
  expect(importBrief('projects', ['Client', 'Project', 'Agreement', 'People'], ['Harbour', 'Website', '', 'Sam'])).toEqual({ name: 'Website', rest: ['Client: Harbour', 'People: Sam'] })
  expect(importBrief('clients', ['Name', 'Contact', 'Days to pay'], ['Harbour', '', '14'])).toEqual({ name: 'Harbour', rest: ['Days to pay: 14'] })
})

suite('an invoice in the accounts', () => {
  const now = new Date(2026, 2, 5, 12)
  const book = (b: Partial<InvoiceBook>): InvoiceBook => ({
    bookId: 1, service: 'Xero', name: 'Ridgeline', state: 'sent', problem: '', remedy: '', contact: '', contactId: '', canSend: false, signedOut: false, off: false, seen: 'unpaid',
    seenAt: new Date(2026, 2, 5, 10, 42).toISOString(), totalPence: 120000, paidPence: 0, differs: false, waits: false, old: [], ...b,
  })
  const say = (status: 'draft' | 'issued' | 'paid' | 'void', b: Partial<InvoiceBook>) => {
    const l = bookLine({ status, totalPence: 120000 }, book(b), now)
    return l && [l.text, l.more, l.bad]
  }
  test.each([
    ['issued', {}, ['In Xero. Not paid there.', 'Checked today at 10:42.', false]],
    ['paid', {}, ['In Xero. Paid here, but not there.', 'Checked today at 10:42.', false]],
    ['paid', { seen: 'paid', paidPence: 120000 }, ['Paid in Xero.', 'Checked today at 10:42.', false]],
    ['issued', { seen: 'paid', paidPence: 120000 }, ['Paid in Xero, but marked as unpaid here.', 'Checked today at 10:42.', false]],
    ['issued', { paidPence: 40000 }, ['£400.00 of £1,200.00 is paid in Xero.', 'Checked today at 10:42.', false]],
    ['issued', { totalPence: 120001, differs: true }, ['In Xero. Not paid there. The total there is £1,200.01, and here it is £1,200.00.', 'Checked today at 10:42.', true]],
    ['issued', { seen: 'void' }, ['It has been voided or deleted in Xero, but not here. Void it here too. If it is still owed, choose Draft again after that.', 'Checked today at 10:42.', true]],
    ['void', { seen: 'void' }, ['Voided in Xero too.', '', false]],
    ['issued', { state: '', canSend: true }, ['Not in Xero.', '', false]],
    ['issued', { state: 'waiting' }, ['On its way to Xero.', '', false]],
    ['issued', { state: 'stopped', problem: 'There is no contact called Kestrel in Xero.' }, ['Not in Xero. There is no contact called Kestrel in Xero.', '', true]],
    ['void', { state: '' }, undefined],
    ['void', {}, ['Void here, but still in Xero. Void it there too.', 'Checked today at 10:42.', true]],
    ['void', { seen: 'paid', paidPence: 120000 }, ['Void here, but it has been paid in Xero. Remove the payment there and void it, or issue it again here.', 'Checked today at 10:42.', true]],
    ['void', { state: 'sending' }, ['Void here. Hoursettle is finding out whether it is in Xero.', '', false]],
    ['paid', { seen: 'void' }, ['Paid here, but voided or deleted in Xero. If it was paid, put it back there. If not, mark it as not paid here, then void it.', 'Checked today at 10:42.', true]],
    ['draft', { state: '' }, undefined],
    ['issued', { service: '' }, undefined],
  ] as const)('%s, %o', (status, b, want) => expect(say(status, b as Partial<InvoiceBook>)).toEqual(want))
})
