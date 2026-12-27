// These match the JSON sent by the API. Lengths of time are whole minutes,
// money is whole pence, dates are 2026-03-31 and months are 2026-03.

export type Role = 'member' | 'manager'
export type Kind = 'payg' | 'retainer' | 'monthly' | 'rollover' | 'averaged' | 'fixed'
export type InvoiceStatus = 'draft' | 'issued' | 'paid' | 'void'

export interface User {
  id: number
  email: string
  name: string
  role: Role
  active: boolean
}

export interface Session {
  needsSetup: boolean
  user: User | null
}

export interface Team {
  users: User[]
  invites: { id: number; email: string; role: Role; expiresAt: string }[]
}

export interface Settings {
  companyName: string
  address: string
  paymentDetails: string
  paymentDays: number
  taxLabel: string
  taxRateBasisPoints: number
  nextInvoice: number
}

export interface Client {
  id: number
  name: string
  contactName: string
  contactEmail: string
  address: string
  active: boolean
}

export interface Project {
  id: number
  name: string
  clientId: number | null
  clientName: string
  agreementId: number | null
  agreementName: string
  active: boolean
  memberIds: number[]
}

export interface TimeEntry {
  id: number
  userId: number
  userName: string
  projectId: number
  projectName: string
  clientName: string
  workedOn: string
  countsIn: string
  minutes: number
  description: string
  billable: boolean
  locked: boolean
}

export interface Balance {
  agreementId: number
  clientName: string
  agreementName: string
  last: string | null
  allowedMinutes: number
  usedMinutes: number
}

export interface Terms {
  from: string
  monthlyFeePence: number
  allowanceMinutes: number
  overageRatePence: number
}

export interface Agreement {
  id: number
  clientId: number
  clientName: string
  name: string
  kind: Kind
  start: string
  end: string | null
  windowMonths: number
  billOverage: boolean
  carryUnused: boolean
  carryCapMinutes: number | null
  fixedFeePence: number | null
  estimateMinutes: number | null
  terms: Terms[]
}

export interface MonthLine {
  month: string
  closed: boolean
  feePence: number
  allowedMinutes: number
  usedMinutes: number
  varianceMinutes: number
  balanceMinutes: number
}

export interface Window {
  first: string
  last: string
  months: MonthLine[]
  settled: boolean
  carriedInMinutes: number
  balanceMinutes: number
  billedMinutes: number
  waivedMinutes: number
  waivedReason: string
  ratePence: number
  amountPence: number
  absorbedMinutes: number
  expiredMinutes: number
  carriedOutMinutes: number
}

export interface InvoiceRef {
  id: number
  status: InvoiceStatus
  number: number | null
}

export interface AgreementDetail extends Agreement {
  firstOpen: string
  canReopen: boolean
  usedMinutes: number
  overrides: Record<string, number>
  windows: Window[]
  invoice: InvoiceRef | null
}

export interface MonthEndItem {
  agreement: Agreement
  month: string
  closed: boolean
  line: MonthLine
  window: Window
  invoice: InvoiceRef | null
  time: {
    id: number
    userName: string
    projectName: string
    workedOn: string
    minutes: number
    description: string
    late: boolean
  }[]
}

export interface MonthEnd {
  month: string
  items: MonthEndItem[]
}

export interface InvoiceSummary extends InvoiceRef {
  clientName: string
  agreementName: string
  month: string | null
  issuedOn: string | null
  dueOn: string | null
  overdue: boolean
  totalPence: number
}

export interface Statement {
  months: { month: string; allowedMinutes: number; usedMinutes: number }[]
  settled: boolean
  last: string
  carriedInMinutes: number
  balanceMinutes: number
  waivedMinutes: number
  billedMinutes: number
  carriedOutMinutes: number
}

export interface Invoice extends InvoiceRef {
  agreementId: number
  month: string | null
  issuedOn: string | null
  dueOn: string | null
  overdue: boolean
  sellerName: string
  sellerAddress: string
  paymentDetails: string
  buyerName: string
  buyerContact: string
  buyerAddress: string
  lines: { description: string; amountPence: number }[]
  subtotalPence: number
  taxLabel: string
  taxRateBasisPoints: number
  taxPence: number
  totalPence: number
  statement: Statement | null
}
