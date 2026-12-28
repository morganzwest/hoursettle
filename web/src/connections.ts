import { listed, longDate, money, moment, words } from './format'
import type { ImportKind, ImportPreview, Invoice, InvoiceBook } from './types'

// What the import and accounting pages say, in one place.

const plural = (n: number, one: string) => `${n.toLocaleString('en-GB')} ${one}${n === 1 ? '' : 's'}`

/** How many of a kind: "126 lines of time", "1 client". */
export const countOf = (kind: ImportKind, n: number) => (kind === 'time' ? `${plural(n, 'line')} of time` : plural(n, kind.slice(0, -1)))

/** What a file holds, in a sentence. */
export function importSummary(p: ImportPreview): string {
  const parts = [
    [p.new, 'new'],
    [p.existing, 'already there'],
  ].filter(([n]) => n).map(([n, what], i) => `${i ? n!.toLocaleString('en-GB') : plural(n as number, 'line')} ${n === 1 ? 'is' : 'are'} ${what}`)
  if (p.wrong) parts.push(`${parts.length ? p.wrong.toLocaleString('en-GB') : plural(p.wrong, 'line')} ${p.wrong === 1 ? 'has' : 'have'} a problem`)
  return parts.length ? listed(parts) + '.' : 'There is nothing in this file but its headings.'
}

/** For time: how much is new, and when it is from. */
export function importSpan(p: ImportPreview): string {
  if (!p.minutes || !p.from || !p.to) return ''
  return `${words(p.minutes)}, ${p.from === p.to ? `on ${longDate(p.from)}` : `from ${longDate(p.from)} to ${longDate(p.to)}`}.`
}

/** A client or project from a file, for a phone: its name, then the rest with what each part is. */
export function importBrief(kind: ImportKind, columns: string[], cells: string[]): { name: string; rest: string[] } {
  const name = kind === 'projects' ? 1 : 0
  return { name: cells[name] ?? '', rest: cells.flatMap((c, i) => (c && i !== name ? [`${columns[i]}: ${c}`] : [])) }
}

export interface BookLine {
  text: string
  /** Quieter, after the text. */
  more: string
  bad: boolean
}

/** How an invoice stands in the accounts, or nothing if there is nothing to say. */
export function bookLine(inv: Pick<Invoice, 'status' | 'totalPence' | 'topUpMinutes'>, b: InvoiceBook, now = new Date()): BookLine | undefined {
  const line = (text: string, more = '', bad = false): BookLine => ({ text, more, bad })
  if (!b.service || inv.status === 'draft') return undefined
  switch (b.state) {
    case '':
      return b.canSend && inv.status !== 'void' ? line(`Not in ${b.service}.`) : undefined
    case 'waiting':
    case 'sending':
      if (inv.status === 'void') return line(`Void here. Hoursettle is finding out whether it is in ${b.service}.`)
      return line(`On its way to ${b.service}.`, b.problem)
    case 'stopped':
      return line(`Not in ${b.service}. ${b.problem}`, '', true)
  }
  const checked = b.seenAt ? `Checked ${moment(b.seenAt, now)}.` : ''
  if (inv.status === 'void') {
    if (b.seen === 'void') return line(`Voided in ${b.service} too.`)
    if (b.paidPence > 0) return line(`Void here, but it has been paid in ${b.service}. Remove the payment there and void it, or issue it again here.`, checked, true)
    return line(`Void here, but still in ${b.service}. Void it there too.`, checked, true)
  }
  if (b.seen === 'void') {
    return inv.status === 'paid'
      ? line(`Paid here, but voided or deleted in ${b.service}. If it was paid, put it back there. If not, mark it as not paid here, then void it.`, checked, true)
      : line(`It has been voided or deleted in ${b.service}, but not here. Void it here too. If it is still owed, ${inv.topUpMinutes ? 'top up again from the same date, as voiding it takes the hours back' : 'choose Draft again after that'}.`, checked, true)
  }
  const total = b.differs ? ` The total there is ${money(b.totalPence)}, and here it is ${money(inv.totalPence)}.` : ''
  if (b.seen === 'paid') return line(`Paid in ${b.service}${inv.status === 'issued' ? ', but marked as unpaid here' : ''}.${total}`, checked, b.differs)
  if (b.paidPence > 0) return line(`${money(b.paidPence)} of ${money(b.totalPence)} is paid in ${b.service}.${total}`, checked, b.differs)
  return line(`In ${b.service}. ${inv.status === 'paid' ? 'Paid here, but not there.' : 'Not paid there.'}${total}`, checked, b.differs)
}

/** What a webhook can be told about. */
export const eventNames: Record<string, string> = {
  'client.added': 'Client added',
  'client.changed': 'Client changed',
  'project.added': 'Project added',
  'project.changed': 'Project changed',
  'month.closed': 'Month closed',
  'month.reopened': 'Month reopened',
  'invoice.issued': 'Invoice issued',
  'invoice.paid': 'Invoice paid',
  'invoice.unpaid': 'Invoice marked as not paid',
  'invoice.voided': 'Invoice voided',
  test: 'Test',
}
