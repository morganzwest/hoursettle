import { longMonth, percent } from './format'
import type { Invoice, InvoicePart } from './types'

/** An agreement and its month, such as "Support, March 2026". */
export const partLabel = (p: InvoicePart) => p.name + (p.month ? `, ${longMonth(p.month)}` : '')

/** Whether staff can choose if a client sees an invoice in the portal, or need to know that they cannot. */
export const hasPortalSwitch = (inv: Invoice) => inv.status !== 'void' && !!(inv.portalOn || !inv.inPortal)

/** A line of an invoice as it is printed. */
export interface Row {
  label: string
  pence?: number
  bold?: boolean
  indent?: boolean
  /** Counted in the heading above. */
  muted?: boolean
}

/** Lays out the lines as the PDF does: if there are several parts, each month's are under a heading. */
export function invoiceRows(inv: Invoice): Row[] {
  const rows: Row[] = []
  const several = inv.parts.length > 1
  const charges = inv.lines.filter((l) => l.kind !== 'discount')
  let headed = -1
  let summed = false
  for (const l of inv.lines) {
    const place = l.part ?? 0
    const part = inv.parts[place]
    const indent = several && !l.kind && !!part?.month
    if (indent && headed !== place) {
      const alone = inv.lines.filter((o) => !o.kind && (o.part ?? 0) === place).length === 1
      rows.push({ label: partLabel(part), pence: alone ? undefined : part.amountPence, bold: true })
      headed = place
      summed = !alone
    }
    if (l === inv.lines.find((o) => o.kind === 'discount') && charges.length > 1) {
      rows.push({ label: 'Charges', pence: charges.reduce((n, c) => n + c.amountPence, 0), bold: true })
    }
    rows.push({ label: l.description + (l.percentBasisPoints ? `, ${percent(l.percentBasisPoints)}` : ''), pence: l.amountPence, indent, muted: indent && summed })
  }
  return rows
}

export type Discount = { pence: number } | { basisPoints: number }

/** What discounts leave of the charges, and whether they fit. The server has the last word, in internal/billing. */
export function takeOff(charges: number, discounts: Discount[]): { left: number; fit: boolean } {
  let left = charges
  let asked = 0
  for (const d of discounts) {
    const ask = 'pence' in d ? d.pence : Math.floor((charges * d.basisPoints + 5000) / 10000)
    asked += 'pence' in d ? d.pence * 10000 : charges * d.basisPoints
    left -= Math.min(ask, left)
  }
  return { left, fit: asked <= charges * 10000 }
}
