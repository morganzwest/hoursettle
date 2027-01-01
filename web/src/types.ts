// These match the JSON sent by the API. Lengths of time are whole minutes,
// money is whole pence, dates are 2026-03-31 and months are 2026-03.

export type Role = 'member' | 'manager' | 'admin'
export type Scope = 'work' | 'clients' | 'billing' | 'admin'
export type TeamKind = 'sales' | 'success'
export type Kind = 'payg' | 'retainer' | 'monthly' | 'rollover' | 'averaged' | 'fixed' | 'prepaid'
export type InvoiceStatus = 'draft' | 'issued' | 'paid' | 'void'
export type Flag = 'over' | 'heading' | 'near' | 'ending' | 'quiet' | 'nothing'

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
  /** The version of the company's logo, if it has one. */
  logo?: string
  /** Clients can sign in too, on a page of their own. */
  portal?: boolean
  /** Links can be emailed, and forgotten passwords replaced. */
  email: boolean
  /** The company sends reminders about late invoices. */
  reminders?: boolean
  /** Ways to log and check time that are on for them. */
  time?: TimeFeatures
}

export interface Person extends User {
  /** For admins only. */
  protection?: { password: boolean; passkeys: number; codes: boolean; sso: boolean; scim: boolean }
}

export interface People {
  users: Person[]
  invites: { id: number; email: string; role: Role; expiresAt: string; team: string; emailStatus?: EmailState; emailProblem?: string }[]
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
  hasName: boolean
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
  /** Where invoices go, if not to the contact. */
  invoiceEmail?: string
  /** No reminders about late invoices. */
  remindersPaused?: boolean
  /** No emails about hours used. */
  alertsPaused?: boolean
  /** One invoice for everything. */
  combineInvoices?: boolean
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
  /** Those of the agreement that is closest to running out, or furthest over. */
  allowedMinutes: number
  usedMinutes: number
  /** How many agreements have hours to run out of. */
  limits: number
  limited: boolean
  /** Agreed on top of those allowed. */
  extraMinutes?: number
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
  alerts: ClientAlert[]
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
  balance: Standing | null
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
  alerts: ClientAlert[]
  alertState: AlertState
}

/** An alert about hours used that a client is about to be sent. */
export interface ClientAlert {
  id: number
  clientId: number
  clientName: string
  agreementId: number
  agreementName: string
  to: string
  on: string
  canStop: boolean
  /** What it would say now. */
  allowedMinutes: number
  usedMinutes: number
}

/** Whether a client is sent alerts, and if not, why. */
export type AlertState = 'on' | 'off' | 'paused' | 'nowhere' | 'hidden'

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
  clientId: number | null
  clientName: string
  agreementName: string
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
  kind: Kind
  last: string | null
  allowedMinutes: number
  usedMinutes: number
  /** Agreed on top of those allowed. */
  extraMinutes?: number
  /** The next prepaid hours to expire, and the last day to use them. */
  expires?: string
  expiringMinutes?: number
  /** Prepaid hours that have expired since the latest top-up. */
  expiredMinutes?: number
}

/** Where an agreement's hours are heading at the pace so far. */
export interface Forecast {
  state: 'early' | 'little' | 'over' | 'agreed' | 'target' | 'spare' | 'lasts' | 'expires' | 'long'
  /** When to look again, if it is too early. */
  from?: string
  until?: string
  /** Over, to spare or not used in time. */
  minutes: number
  /** Agreed on top of those allowed, and in no other figure. */
  extraMinutes?: number
  /** It is over now. */
  already: boolean
  workedMinutes: number
  days: number
  costPence?: number
}

/** How an agreement's hours stand. Clients only ever see the balance. */
export interface Standing extends Balance {
  forecast: Forecast | null
  /** The user's own projects behind these hours, in a list of them. */
  projectIds?: number[]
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
  /** The first month that is invoiced here, if that is not the one it starts in. */
  invoicedFrom?: string
  /** Another has taken over from it. Only in the list. */
  succeeded?: boolean
}

export interface MonthLine {
  month: string
  closed: boolean
  feePence: number
  allowedMinutes: number
  usedMinutes: number
  varianceMinutes: number
  balanceMinutes: number
  /** It was invoiced somewhere else, before. */
  elsewhere?: boolean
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
  /** What is billed, by price, after anything waived. */
  parts: Part[]
  /** So far, with anything carried in. */
  includedMinutes: number
  /** Agreed on top, for the whole period. */
  extraMinutes: number
  canAsk: boolean
}

export interface Part {
  minutes: number
  ratePence: number
  amountPence: number
  /** The client agreed to these hours. */
  agreed: boolean
}

/** Hours beyond those a period includes, that a client was asked to agree to. */
/** The portal is off, for everybody or this client, or nobody there can sign in. */
export type NoAnswer = 'company' | 'client' | 'nobody' | 'invited'

export interface ExtraRequest {
  id: number
  first: string
  last: string
  minutes: number
  /** In the period, when they were asked. */
  includedMinutes: number
  ratePence: number
  costPence: number
  message: string
  status: 'waiting' | 'agreed' | 'declined' | 'withdrawn' | 'closed'
  askedBy: string
  askedAt: string
  /** Why nobody can answer it now. */
  blocked?: NoAnswer
  /** Who should have had it by email, and did not. */
  unreached?: string[]
  answeredBy?: string
  answeredByEmail?: string
  note?: string
  endedAt: string | null
}

export interface ClientRequest extends ExtraRequest {
  agreementId: number
  agreementName: string
  clientId: number
  clientName: string
}

export interface PortalRequest extends ExtraRequest {
  agreementName: string
  /** Agreed earlier for the same period. */
  beforeMinutes: number
  /** Only while it waits, and if the client may see it. */
  usedMinutes?: number
}

export interface ExtraQuote {
  first: string
  last: string
  includedMinutes: number
  usedMinutes: number
  agreedMinutes: number
  ratePence: number
  /** Who can answer. */
  to: string[]
  /** Why nobody can. */
  blocked?: NoAnswer
  /** The client sees how many hours are used. */
  showsUsed: boolean
  email: boolean
  taxLabel?: string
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
  requests: ExtraRequest[]
  balance: Standing | null
  prepaid?: PrepaidDetail
  /** The name of the one it took over from. */
  replaces?: string
  replacedBy?: Replacement
}

/** The agreement that took over from another. */
export interface Replacement {
  id: number
  name: string
  start: string
}

/** What an agreement settles last if it ends on a date. */
export interface Ending {
  billedMinutes: number
  amountPence: number
  absorbedMinutes: number
  expiredMinutes: number
}

export interface PrepaidDetail {
  /** Newest first. */
  blocks: Block[]
  months: { month: string; addedMinutes: number; usedMinutes: number; expiredMinutes: number; leftMinutes: number }[]
  latest: number
}

/** Hours bought in one go. */
export interface Block {
  id: number
  minutes: number
  pricePence: number
  from: string
  /** The last day to use them, which is no later than the agreement's. */
  until: string | null
  /** The time limit chosen for them. */
  months: number | null
  leftMinutes: number
  expiredMinutes: number
  /** They have not begun. */
  later: boolean
  invoice: InvoiceRef | null
}

/** Monthly terms to try, or to start an agreement with. */
export interface OtherTerms {
  kind: Kind
  windowMonths: number
  billOverage: boolean
  carryUnused: boolean
  carryCapMinutes: number | null
  monthlyFeePence: number
  allowanceMinutes: number
  overageRatePence: number
}

/** An agreement's finished months, under its own terms and others. */
export interface Replay {
  agreement: Agreement
  /** Months it can begin with. None if no month has finished. */
  starts: string[]
  from: string | null
  to: string | null
  agreed: ReplaySide | null
  other: ReplaySide | null
  /** What was charged up to the last closed period, and what the agreed terms come to for the same months, if that differs. */
  charged: { to: string; billedPence: number; agreedPence: number } | null
  /** The last month that was invoiced elsewhere, if any was. */
  elsewhere?: string
  /** The last month of the last closed period, if any is. */
  closed: string | null
  /** Taken off the invoices for these months, and in none of the figures. */
  discountsPence: number
  suggestions: { name: string; terms: OtherTerms }[]
  replacedBy?: Replacement
  /** The client has yet to answer a request for extra hours. */
  asked: boolean
}

export interface ReplaySide {
  feesPence: number
  extraPence: number
  totalPence: number
  perHourPence: number | null
  usedMinutes: number
  billedMinutes: number
  absorbedMinutes: number
  expiredMinutes: number
  /** Unused, and there for the months after these. */
  carriedMinutes: number
  /** Settled partway through a period. */
  cut: boolean
  months: { month: string; usedMinutes: number; feePence: number; extraPence: number }[]
}

export interface MonthEndItem {
  agreement: Agreement
  month: string
  closed: boolean
  line: MonthLine
  window: Window
  invoice: InvoiceRef | null
  requests: ExtraRequest[]
  /** The void invoice it was on, if it is on no other. */
  voided?: InvoiceRef
  time: {
    id: number
    userName: string
    projectName: string
    workedOn: string
    minutes: number
    description: string
    late: boolean
  }[]
  /** Weeks with time in this month that nobody has approved. */
  unapproved: PersonWeek[]
  /** Other weeks that nobody submitted, so time may be missing. */
  unsubmitted: PersonWeek[]
  /** It cannot be closed until they are approved. */
  blocked: boolean
  /** What was waived when it was last closed. */
  waivedBefore?: { minutes: number; reason: string }
  /** Months invoiced elsewhere that have no time, though they make a difference here. */
  empty?: { months: string[]; allowedMinutes: number; now: boolean; later: boolean }
}

export interface MonthEnd {
  month: string
  items: MonthEndItem[]
  /** Whatever else was on an invoice that was voided, and is on no other. */
  uninvoiced: { agreementId: number; clientName: string; name: string; invoice: InvoiceRef }[]
}

export interface InvoiceSummary extends InvoiceRef {
  clientId: number
  clientName: string
  /** Every agreement on it. */
  agreementName: string
  /** Null if they differ, and then each name has its month. */
  month: string | null
  /** Not shown in the portal. */
  hidden?: boolean
  issuedOn: string | null
  dueOn: string | null
  paidOn: string | null
  overdue: boolean
  /** An online payment is on its way. */
  arriving?: boolean
  /** The last online payment did not go through. */
  paymentFailed?: boolean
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

/** What an invoice is for: a month of an agreement, or its fixed price. */
export interface InvoicePart {
  id?: number
  agreementId?: number
  name: string
  /** Null for a fixed price. */
  month: string | null
  /** Its month is open again. */
  waiting?: boolean
  amountPence: number
  statement: Statement | null
}

export interface InvoiceLine {
  description: string
  /** Below zero for a discount. */
  amountPence: number
  /** Nothing if it was worked out from an agreement. */
  kind?: 'added' | 'discount'
  /** Which part it came from, or the first if missing. */
  part?: number
  percentBasisPoints?: number
  /** What a discount is meant to be, if there is not enough to take it from. */
  wantedPence?: number
}

export interface OtherDraft {
  id: number
  revision: number
  name: string
  subtotalPence: number
  percent?: boolean
  hidden?: boolean
}

export interface Invoice extends InvoiceRef {
  parts: InvoicePart[]
  issuedOn: string | null
  dueOn: string | null
  paidOn: string | null
  overdue: boolean
  /** An online payment is on its way. */
  arriving?: boolean
  sellerName: string
  sellerAddress: string
  companyNumber: string
  taxNumber: string
  paymentDetails: string
  buyerName: string
  buyerContact: string
  buyerAddress: string
  reference: string
  lines: InvoiceLine[]
  subtotalPence: number
  taxLabel: string
  taxRateBasisPoints: number
  taxPence: number
  totalPence: number
  note: string
  // The rest is for staff, and missing in the portal.
  clientId?: number
  revision?: number
  inPortal?: boolean
  /** The client has the portal. */
  portalOn?: boolean
  /** And can see invoices there at present. */
  portalOpen?: boolean
  /** Why a draft cannot be issued yet. */
  problem?: string
  /** Words in a draft that its PDF does not show properly. */
  unprinted?: { where: string; words: string[] }[]
  others?: OtherDraft[]
  /** Whether new charges join this draft, for a client with one invoice for everything. */
  joins?: boolean
  unclosed?: string[]
  canRedraft?: boolean
  /** The prepaid hours it is for. */
  topUpMinutes?: number
}

export interface PortalInvoice extends Invoice {
  /** Left out if the company takes no payments online. */
  payment?: { canPay: boolean; failed?: boolean }
}

export interface Payment {
  id: string
  status: 'creating' | 'open' | 'processing' | 'closed' | 'failed' | 'paid'
  amountPence: number
  currency: string
  openedBy: string
  /** As given to Stripe. */
  payerEmail: string
  reference: string
  at: string
  problem?: 'void' | 'twice' | 'mismatch' | 'unknown' | 'slow' | 'lost' | 'failed' | 'marked' | 'unsure' | 'part' | 'removed' | 'unpaid'
  invoiceId: number | null
  number: number | null
  clientName: string
  dealtWithBy?: string
  /** Somebody has marked the invoice as unpaid since. */
  undone: boolean
  /** The client could pay online after this one. */
  canPay: boolean
  invoiceStatus: InvoiceStatus | ''
}

export interface PaymentStatus {
  /** Why clients cannot pay online now. */
  problem?: string
  /** Why nobody can tell what becomes of payments made before it was turned off. */
  unfollowed?: string
  payments: Payment[]
}

export interface StripePanel {
  enabled: boolean
  hasKey: boolean
  keyHint: string
  live: boolean
  hasSecret: boolean
  webhook: string
  events: string[]
  heardAt: string | null
  /** Something was paid since, and no message came about it. */
  missed: boolean
  problem?: string
  /** Why it cannot be turned on. */
  blocked?: string
  unfinished: number
  portalOff: boolean
  /** For every client, unless one has its own settings. */
  invoicesHidden: boolean
}

/** What an hour of somebody's time costs. */
export interface PersonCost {
  userId: number
  name: string
  active: boolean
  /** Oldest first. The first has no date, and covers everything before the next. */
  costs: { from: string | null; hourPence: number }[]
}

export interface ProfitRow {
  /** Null for internal work. */
  clientId: number | null
  name: string
  minutes: number
  invoicedPence: number
  costPence: number
  profitPence: number
  /** By people with no cost. */
  uncostedMinutes: number
  openMonths: number
  /** Months that were invoiced somewhere else, before. */
  movedMonths: number
  /** Worked on, but not invoiced yet. */
  fixedPence: number
  /** Worked on in these months, and invoiced in others. */
  fixedElsewherePence: number
  /** Invoiced in these months, and worked on in others as well. */
  fixedOverlapPence: number
  /** Top-ups still in draft. */
  prepaidPence: number
  /** Agreements with prepaid hours used in these months, and invoiced in others. */
  prepaidElsewhere: number
  /** With some invoiced in these months, for others as well. */
  prepaidOverlap: number
  /** Agreements over so far, which charge for it after these months. */
  unsettled: number
  /** Agreements that charged in these months for hours over from before as well. */
  earlier: number
}

export interface Profit {
  from: string
  to: string
  clients: ProfitRow[]
  total: ProfitRow
  noCost: { userId: number; name: string; minutes: number }[]
  anyCosts: boolean
  thisMonth: string
}

export type Group = 'client' | 'project' | 'person' | 'agreement' | 'month' | 'week' | 'day'

export interface ReportRow {
  key: string
  /** Empty for internal work, or for a date. */
  name: string
  detail: string
  count: number
  totalMinutes: number
  billableMinutes: number
  /** One for each column across the top. */
  cells?: number[]
  rows?: ReportRow[]
}

export interface TimeReport {
  count: number
  totalMinutes: number
  billableMinutes: number
  before: { from: string; to: string; totalMinutes: number; billableMinutes: number }
  trend: { unit: 'day' | 'week' | 'month'; points: { key: string; totalMinutes: number; billableMinutes: number }[] }
  columns: string[]
  rows: ReportRow[]
  /** The latest ones. A download has them all. */
  entries: TimeEntry[]
}

export interface AgreementReport {
  from: string
  to: string
  rows: {
    id: number
    clientId: number
    clientName: string
    name: string
    kind: Kind
    unlimited: boolean
    allowedMinutes: number
    usedMinutes: number
    billedMinutes: number
    waivedMinutes: number
    feesPence: number
    extraPence: number
    perHourPence: number | null
    openMonths: number
  }[]
  fixed: { id: number; clientId: number; clientName: string; name: string; feePence: number; estimateMinutes: number | null; usedMinutes: number; perHourPence: number | null }[]
  prepaid: { id: number; clientId: number; clientName: string; name: string; addedMinutes: number; usedMinutes: number; expiredMinutes: number; leftMinutes: number; pricePence: number }[]
  feesPence: number
  extraPence: number
  usedMinutes: number
  waivedMinutes: number
  /** Months invoiced somewhere else are left out. */
  elsewhere: boolean
}

export interface Owed {
  clientId: number
  name: string
  totalPence: number
  /** Not due yet, then up to 30, 60 and 90 days late, then later. */
  latePence: number[]
}

export interface InvoiceReport {
  count: number
  subtotalPence: number
  taxPence: number
  totalPence: number
  paidPence: number
  daysToPay: number | null
  months: { month: string; subtotalPence: number }[]
  clients: { clientId: number; name: string; count: number; subtotalPence: number; taxPence: number; totalPence: number; paidPence: number }[]
  owed: Owed[]
  owedTotal: Owed
}

export interface SavedReport {
  id: number
  name: string
  query: string
  shared: boolean
  mine: boolean
  owner: string
}

export interface PortalView {
  time: 'none' | 'totals' | 'entries'
  descriptions: boolean
  people: boolean
  unbilled: boolean
  openMonths: boolean
  hoursLeft: boolean
  invoices: boolean
  downloads: boolean
}

export interface PortalSettings {
  enabled: boolean
  /** Like #1d4ed8, or empty for none. */
  colour: string
  welcome: string
  view: PortalView
}

export interface PortalPanel extends PortalSettings {
  url: string
  clients: { id: number; name: string; enabled: boolean; custom: boolean; contacts: number }[]
}

/** Someone at a client who can use the portal. */
export interface Contact {
  id: number
  clientName: string
  name: string
  email: string
  joined: boolean
  linkExpiresAt?: string
  lastSignInAt?: string
  emailStatus?: EmailState
  emailProblem?: string
}

export interface ClientPortal {
  companyOn: boolean
  enabled: boolean
  /** Null uses the company's settings. */
  view: PortalView | null
  defaults: PortalView
  url: string
  contacts: Contact[]
}

export interface PortalSession {
  open: boolean
  company?: string
  logo?: string
  colour?: string
  contact: Contact | null
  /** Forgotten passwords can be replaced by email. */
  email?: boolean
}

export interface PortalHome {
  clientName: string
  welcome: string
  view: PortalView
  hours?: (Balance & { through: string | null })[]
  months?: { month: string; minutes: number }[]
  invoices?: InvoiceSummary[]
  unpaidPence: number
  /** Being paid online, and not part of what is to pay. */
  arrivingPence?: number
  requests?: PortalRequest[]
  taxLabel?: string
  companyName?: string
}

export interface PortalTime {
  totalMinutes: number
  projects: { name: string; minutes: number }[]
  people?: { name: string; minutes: number }[]
  entries?: { workedOn: string; project: string; person?: string; description?: string; minutes: number; billable: boolean }[]
}

export type Area = 'billing' | 'clients' | 'time' | 'people' | 'access' | 'portal' | 'company'

export interface Activity {
  events: { id: number; at: string; actor: string; area: Area; summary: string }[]
  more: boolean
}

export interface EmailSettings {
  enabled: boolean
  host: string
  port: number
  security: 'starttls' | 'tls' | 'none'
  username: string
  /** Only ever sent in. Leave it out to keep the one saved. */
  password?: string
  fromName: string
  fromAddress: string
  replyTo: string
  copyTo: string
  reminders: boolean
  /** Days after the due date, in order. */
  reminderDays: number[]
  reminderNote: string
  /** Say when an agreement's hours are being used up. */
  staffAlerts: boolean
  clientAlerts: boolean
  alertNote: string
}

export interface EmailPanel extends EmailSettings {
  hasPassword: boolean
  /** Why it cannot be turned on. */
  blocked?: string
  /** What is wrong with the mail server now. */
  problem?: string
  /** Invoices past their due date. */
  late: number
  /** When the next reminder goes. */
  next: string | null
  /** Clients who are not told, because their portal hides these hours. */
  hidden: number
}

export interface SentEmail {
  id: number
  kind:
    | 'invite' | 'reset' | 'sso' | 'portal-invite' | 'portal-reset' | 'invoice' | 'reminder' | 'extra-hours' | 'extra-hours-answer'
    | 'hours' | 'hours-client' | 'nudge' | 'week-returned'
  to: string
  /** For the company's own records. */
  copy?: boolean
  invoiceId?: number
  number?: number
  clientName?: string
  agreementName?: string
  status: EmailState
  problem?: string
  at: string
  sentAt: string | null
  nextAt?: string
}

export type EmailState = 'waiting' | 'sent' | 'failed' | 'cancelled'

export interface SentPage {
  emails: SentEmail[]
  more: boolean
  all: number
  waiting: number
  failed: number
}

export interface InvoiceMail {
  to: string[]
  message: string
}

export interface InvoiceEmails extends InvoiceMail {
  on: boolean
  history: SentEmail[]
  /** Only while it is unpaid, and the company sends reminders. */
  reminder?: { state: 'next' | 'done' | 'stopped' | 'paused' | 'nowhere'; on?: string; to?: string[] }
}

export interface EmailStatus {
  on: boolean
  problem?: string
  /** Unpaid invoices whose latest email did not reach everybody. */
  failed: { id: number; number: number }[]
  /** The next day reminders go out, if it is soon. */
  nextOn: string | null
  next: { invoiceId: number; number: number; clientName: string; dueOn: string; to: string[]; totalPence: number }[]
}

export interface TimeFeatures {
  approval: boolean
  /** They have hours to log each week. */
  expected: boolean
  timer: boolean
  calendar: boolean
  /** They may have weeks to approve. */
  approver: boolean
}

export type WeekStatus = 'open' | 'submitted' | 'approved' | 'returned'

/** A week, or the part of it in one month. */
export interface WeekRef {
  first: string
  last: string
  status: WeekStatus
}

export interface PersonWeek extends WeekRef {
  userId: number
  userName: string
}

export interface WeekPart extends WeekRef {
  minutes: number
  /** Since it was approved. */
  changed: boolean
  note: string
  reason: string
  by: string
  /** It needs approval, or has it. */
  needed: boolean
  /** It needs to be submitted. */
  asked: boolean
  /** Its month is, so nothing is left to approve. */
  closed: boolean
  /** Other people who can approve it. */
  approvers: string[]
}

export interface WeekView {
  approval: boolean
  parts: WeekPart[]
  minutes: number
  expectedMinutes: number | null
  nudged: boolean
  /** Other weeks that were sent back, or are over and not submitted. One in two months is here once. */
  overdue: WeekRef[]
}

export interface ApprovalWeek extends PersonWeek {
  active: boolean
  minutes: number
  billableMinutes: number
  /** In months already closed. */
  lockedMinutes: number
  changed: boolean
  note: string
  reason: string
  submittedAt: string | null
  over: boolean
  version: string
  expectedMinutes: number | null
}

export interface ApprovalDetail extends ApprovalWeek {
  time: TimeEntry[]
}

export interface Approvals {
  submitted: ApprovalWeek[]
  missing: ApprovalWeek[]
  /** Weeks on their team that only a manager can approve. */
  beyond: number
  /** In the last two weeks. */
  approved: PersonWeek[]
}

export interface Timer {
  id: number
  startedOn: string
  startedAt: string
  seconds: number
  long: boolean
  projectId: number | null
  description: string
  billable: boolean
}

export interface CalendarInfo {
  connected: boolean
  site?: string
  readAt?: string
}

export interface Meeting {
  key: string
  day: string
  start: string
  end: string
  minutes: number
  title: string
  private: boolean
  repeats: boolean
  ignored?: 'one' | 'series'
  projectId: number | null
  description: string
  billable: boolean
}

export interface Meetings {
  connected: boolean
  meetings: Meeting[]
  problem?: string
}

export interface TimeSettings {
  approval: 'off' | 'warn' | 'block'
  /** A Monday. */
  approvalFrom: string
  weekMinutes: number | null
  nudges: boolean
  /** The next Friday, if no email goes then. */
  skip: string | null
  timers: boolean
  calendars: boolean
  people: { userId: number; weekMinutes: number }[]
}

export interface TimePanel extends TimeSettings {
  nextNudge: string
  emailOn: boolean
  calendarsBlocked?: string
}

// Connections: import, accounting, API keys and webhooks.

export type ImportKind = 'clients' | 'projects' | 'time'

export interface ImportPreview {
  kind: ImportKind
  file: string
  new: number
  existing: number
  wrong: number
  /** Headings that are not used. */
  unused: string[]
  problems: { where: string; message: string }[]
  columns: string[]
  /** The first of them. */
  rows: { line: number; existing: boolean; cells: string[]; note?: string }[]
  /** Stands for exactly this outcome. Saving needs it. */
  check: string
  saved: boolean
  minutes: number
  from: string | null
  to: string | null
  /** Lines of time that can no longer be billed. */
  unbillable: number
  /** From months that have finished. Prepaid is for time taken from hours they have bought. */
  willBill: { id: number; agreement: string; minutes: number; from: string; to: string; prepaid: boolean }[]
  /** Billed already, but under agreements that would still invoice those months. */
  willAsk: { id: number; agreement: string; minutes: number; from: string; to: string; prepaid: boolean }[]
  /** From closed months that were invoiced elsewhere, so it does not count. */
  tooLate: ImportPreview['willAsk']
  /** Named by project. */
  without: ImportPreview['willAsk']
  newPeople: string[]
  /** People missing who could be added. */
  canAdd: number
  /** The importer's own weeks that need approving after this. */
  toApprove: number
  newClients: string[]
  newProjects: [client: string, name: string][]
}

export interface ImportRecord {
  id: number
  kind: ImportKind
  file: string
  added: number
  by: string
  at: string
  undoneAt: string | null
  /** Lines that undoing would take away, or 0 if it cannot be undone. */
  undo: number
  /** Some of it is in a closed month. */
  locked: boolean
}

export type Provider = 'xero' | 'quickbooks'

export interface AccountingPanel {
  provider: Provider | ''
  clientId: string
  sandbox: boolean
  hasSecret: boolean
  redirect: string
  /** The server has no secret key. */
  noKey: boolean
  /** Connections are turned off on the server. */
  off: boolean
  connected: boolean
  /** Whose accounts they are. */
  books: string
  signedOut: boolean
  problem: string
  checkedAt: string | null
  account: string
  accountName: string
  taxes: { rateBasisPoints: number; code: string; name: string }[]
  send: boolean
  /** Why connecting failed, once. */
  notice?: string
}

export interface AccountingChoices {
  accounts: { code: string; name: string }[]
  taxes: { code: string; name: string; rateBasisPoints: number }[]
  /** Those of the next few invoice numbers that are taken there. */
  used: string[]
}

/** How the invoices in the accounts stand. */
export interface BookItem { invoiceId: number; number: number; clientName: string; problem: string; remedy: '' | 'contact'; sent: boolean; issuedOn?: string; totalPence?: number }

export interface Books {
  id: number
  service: string
  name: string
  ready: boolean
  signedOut: boolean
  problem: string
  checkedAt: string | null
  waiting: number
  /** Connections are turned off on the server. */
  off: boolean
  /** Invoices that need somebody. */
  items: BookItem[]
  /** Owed, and issued before this was connected or while sending was off. */
  unsent: BookItem[]
}

/** One invoice in the accounts. */
export interface InvoiceBook {
  /** Which accounts these are, to choose a contact from. */
  bookId: number
  /** Empty if nothing is connected. */
  service: string
  name: string
  state: '' | 'waiting' | 'sending' | 'stopped' | 'sent'
  problem: string
  remedy: '' | 'contact'
  contact: string
  contactId: string
  canSend: boolean
  signedOut: boolean
  /** Connections are turned off on the server. */
  off: boolean
  seen: '' | 'unpaid' | 'paid' | 'void'
  seenAt: string | null
  totalPence: number
  paidPence: number
  differs: boolean
  /** No reminder goes until payments have been checked. */
  waits: boolean
  /** Accounts it is in that are no longer connected. */
  old: { service: string; name: string }[]
}

export interface ApiKey {
  id: number
  name: string
  permissions: string[]
  lastDay: string | null
  ending: string
  expired: boolean
  madeBy: string
  makerLeft: boolean
  createdAt: string
  lastUsedAt: string | null
}

export interface Webhook {
  id: number
  url: string
  events: string[]
  enabled: boolean
  /** Why the latest message was not accepted. */
  problem: string
  lastAt: string | null
}

export interface WebhookMessage {
  id: number
  messageId: string
  event: string
  status: 'waiting' | 'accepted' | 'failed' | 'cancelled'
  attempts: number
  answer: number | null
  problem: string
  at: string
  triedAt: string | null
  nextAt: string | null
}
