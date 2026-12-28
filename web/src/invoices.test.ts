import { expect, test } from 'vitest'
import { parsePercent, percent } from './format'
import { invoiceRows, takeOff } from './invoices'
import type { Invoice } from './types'

test('discounts never take more than there is', () => {
  expect(takeOff(1005, [{ basisPoints: 1000 }])).toEqual({ left: 904, fit: true })
  expect(takeOff(1000, [{ pence: 500 }, { basisPoints: 1000 }])).toEqual({ left: 400, fit: true })
  expect(takeOff(101, [{ basisPoints: 5000 }, { basisPoints: 5000 }])).toEqual({ left: 0, fit: true })
  expect(takeOff(1000, [{ pence: 1001 }])).toEqual({ left: 0, fit: false })
})

test('percentages', () => {
  expect(percent(1250)).toBe('12.5%')
  expect(parsePercent('12.5 %')).toBe(1250)
  expect(parsePercent('ten')).toBe(null)
})

const month = (name: string, amountPence: number) => ({ name, month: '2026-03', amountPence, statement: null })
const rows = (inv: Partial<Invoice>) => invoiceRows(inv as Invoice).map((r) => `${r.indent ? '  ' : ''}${r.label}${r.pence === undefined ? '' : ' ' + r.pence}`)

test('one agreement is laid out plainly', () => {
  expect(rows({ parts: [month('Support', 300)], lines: [{ description: 'Fee', amountPence: 100 }, { description: 'Extra', amountPence: 200 }] })).toEqual(['Fee 100', 'Extra 200'])
})

test('several agreements each have a heading', () => {
  const inv = {
    parts: [month('Support', 300), month('Advice', 50), { name: 'Site', month: null, amountPence: 500, statement: null }],
    lines: [
      { description: 'Fee', amountPence: 100 }, { description: 'Extra', amountPence: 200 }, { description: 'Hours', amountPence: 50, part: 1 },
      { description: 'Site, fixed price', amountPence: 500, part: 2 }, { description: 'Books', amountPence: 10, kind: 'added' as const },
      { description: 'Loyalty', amountPence: -86, kind: 'discount' as const, percentBasisPoints: 1000 },
    ],
  }
  expect(rows(inv)).toEqual([
    'Support, March 2026 300', '  Fee 100', '  Extra 200', 'Advice, March 2026', '  Hours 50', 'Site, fixed price 500', 'Books 10', 'Charges 860', 'Loyalty, 10% -86',
  ])
})
