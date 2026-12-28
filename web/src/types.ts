// These match the JSON sent by the API. Lengths of time are whole minutes,
// money is whole pence, dates are 2026-03-31 and months are 2026-03.

export type Role = 'member' | 'manager' | 'admin'
export type Scope = 'work' | 'clients' | 'billing' | 'admin'
export type TeamKind = 'sales' | 'success'
export type Kind = 'payg' | 'retainer' | 'monthly' | 'rollover' | 'averaged' | 'fixed'
export type InvoiceStatus = 'draft' | 'issued' | 'paid' | 'void'
export type Flag = 'over' | 'near' | 'ending' | 'quiet' | 'nothing'

export interface Membership {
  id: number
  name: string
  kind: TeamKind
  lead: boolean
  seesMoney: boolean
}

export interface User {
  id: number
  email: string
  name: string
  role: Role
  active: boolean
  teams: Membership[]
  scopes: Scope[]
}

export interface SignInOptions {
  password: boolean
  passkeys: boolean
  oidc: string | null
  saml: string | null
}

export interface Session {
  needsSetup: boolean
  user: User | null
  /** What is left to do before they are signed in. */
  step?: 'code' | 'enrol'
  options?: SignInOptions
  notice?: string
}

export interface Person extends User {
  /** For admins only. */
  protection?: { password: boolean; passkeys: number; codes: boolean; sso: boolean; scim: boolean }
}

export interface People {
  users: Person[]
  invites: { id: number; email: string; role: Role; expiresAt: string; team: string }[]
}

export interface Team {
  id: number
  name: string
  kind: TeamKind
  seesMoney: boolean
  members: { userId: number; name: string; lead: boolean; active: boolean }[]
  clients: number
  synced: boolean
}

export interface Account {
  hasPassword: boolean
  passkeys: { id: number; name: string; createdAt: string; lastUsedAt: string | null }[]
  codes: boolean
  recoveryCodes: number
  allowPasswords: boolean
  allowPasskeys: boolean
  allowCodes: 'off' | 'optional' | 'required'
}

export interface AuthSettings {
  password: boolean
  passkeys: boolean
  codes: 'off' | 'optional' | 'required'
  domains: string[]
  create: boolean
  oidc: { on: boolean; name: string; issuer: string; clientId: string; secret?: string }
  saml: { on: boolean; name: string; metadata: string }
  scim: boolean
}

export interface AuthPanel extends AuthSettings {
  hasKey: boolean
  hasOidcSecret: boolean
  scimTokenAt: string | null
  urls: { oidcRedirect: string; samlEntity: string; samlAnswer: string; scim: string }
  groups: { id: number; name: string; teamId: number | null; members: number[] }[]
  method: string
}

export interface Settings {
  companyName: string
  address: string
  companyNumber: string
  paymentDetails: string
  paymentDays: number
  taxLabel: string
  taxNumber: string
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
  /** Their purchase order or account number, for invoices. */
  reference: string
  /** Null means the company's usual. */
  paymentDays: number | null
}

export interface ClientTeam {
  teamId: number
  name: string
  kind: TeamKind
  ownerId: number | null
  ownerName: string
}

/** A client at a glance. Money is missing for anyone who may not see it. */
export interface ClientCard extends Client {
  teams: ClientTeam[]
  projects: number
  agreements: number
  allowedMinutes: number
  usedMinutes: number
  flags: Flag[]
  lastWorkedOn: string | null
  endsOn: string | null
  monthlyValuePence?: number
}

export interface MonthTotal {
  month: string
  usedMinutes: number
  billedPence?: number
}

export interface Dashboard {
  team: Team | null
  clients: ClientCard[]
  months: MonthTotal[]
  monthlyValuePence?: number
  /** Agreements with a finished month to close, across every client. */
  toClose: number
}

export interface ClientAgreement {
  id: number
  name: string
  kind: Kind
  start: string
  end: string | null
  inForce: boolean
  windowMonths: number
  allowanceMinutes: number
  balance: Balance | null
  monthlyFeePence?: number
  overageRatePence?: number
  fixedFeePence?: number | null
}

export interface ClientDetail extends ClientCard {
  agreementList: ClientAgreement[]
  projectList: Project[]
  months: MonthTotal[]
  work: { id: number; workedOn: string; userName: string; projectName: string; minutes: number; description: string }[]
  invoices?: InvoiceSummary[]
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
  paidOn: string | null
  overdue: boolean
  reference: string
  subtotalPence: number
  taxRateBasisPoints: number
  taxPence: number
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
  paidOn: string | null
  overdue: boolean
  sellerName: string
  sellerAddress: string
  companyNumber: string
  taxNumber: string
  paymentDetails: string
  buyerName: string
  buyerContact: string
  buyerAddress: string
  reference: string
  lines: { description: string; amountPence: number }[]
  subtotalPence: number
  taxLabel: string
  taxRateBasisPoints: number
  taxPence: number
  totalPence: number
  statement: Statement | null
}

export interface ReportRow {
  name: string
  detail: string
  totalMinutes: number
  billableMinutes: number
}

export interface TimeReport {
  count: number
  totalMinutes: number
  billableMinutes: number
  clients: ReportRow[]
  projects: ReportRow[]
  people: ReportRow[]
  /** The latest ones. The CSV has them all. */
  entries: TimeEntry[]
}

export type Area = 'billing' | 'clients' | 'time' | 'people' | 'access' | 'company'

export interface Activity {
  events: { id: number; at: string; actor: string; area: Area; summary: string }[]
  more: boolean
}
