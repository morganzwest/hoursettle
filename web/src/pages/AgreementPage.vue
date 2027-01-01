<script setup lang="ts">
import { ChevronDownIcon, PencilIcon } from '@lucide/vue'
import { computed, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DatePicker from '../components/DatePicker.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ExtraDialog from '../components/ExtraDialog.vue'
import ExtraNote from '../components/ExtraNote.vue'
import ForecastLine from '../components/ForecastLine.vue'
import FormField from '../components/FormField.vue'
import HoursBar from '../components/HoursBar.vue'
import InvoicedFromField from '../components/InvoicedFromField.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import PrepaidPanel from '../components/PrepaidPanel.vue'
import SettlementChart from '../components/SettlementChart.vue'
import TermsDialog from '../components/TermsDialog.vue'
import TextField from '../components/TextField.vue'
import TopUpDialog from '../components/TopUpDialog.vue'
import { addDays, clock, describe, hasAllowance, longDate, longMonth, money, monthName, parseTime, period, short, signed, timeHint, today, words } from '../format'
import { can } from '../session'
import type { AgreementDetail, ExtraRequest, InvoiceRef, MonthLine, Window } from '../types'

const props = defineProps<{ id: string }>()
const router = useRouter()
const route = useRoute()
const path = '/agreements/' + props.id
const { data: a, error: loadError, reload } = useLoad(() => api.get<AgreementDetail>(path))

const measured = computed(() => !!a.value && hasAllowance(a.value))
const lastClosed = computed(() => (a.value ? addDays(a.value.firstOpen + '-01', -1).slice(0, 7) : ''))
const requestsIn = (w: Window) => a.value!.requests.filter((r) => r.first === w.first)
/** Those for a period that was never reached, because the agreement ended first. */
const otherRequests = computed(() => a.value?.requests.filter((r) => !a.value!.windows.some((w) => w.first === r.first)) ?? [])

/** Whether more time can still be worked in it. */
const running = (w: Window) => w.last >= today().slice(0, 7) && !w.months.at(-1)!.closed && !(a.value!.end && a.value!.end < today())

function result(w: Window): string {
  if (w.months.every((m) => m.elsewhere)) return 'Invoiced elsewhere.'
  if (!w.settled || running(w)) return `Settles at the end of ${monthName(w.last)}.`
  const parts: string[] = []
  if (w.parts.length) {
    const agreed = w.parts.some((p) => p.agreed)
    parts.push(`${w.parts.map((p, i) => `${words(p.minutes)} ${i ? '' : w.months.at(-1)!.closed ? 'billed ' : 'to bill '}at ${money(p.ratePence)}${p.agreed ? ' as agreed' : agreed ? ' not agreed' : ''}`).join(', ')}, ${money(w.amountPence)}.`)
  }
  if (w.waivedMinutes) parts.push(`${words(w.waivedMinutes)} waived: ${w.waivedReason}.`)
  if (w.absorbedMinutes) parts.push(`${words(w.absorbedMinutes)} over, not billed.`)
  if (w.carriedOutMinutes) parts.push(`${words(w.carriedOutMinutes)} carried forward.`)
  if (w.expiredMinutes) parts.push(`${words(w.expiredMinutes)} unused and expired.`)
  return parts.join(' ') || 'Exactly on target.'
}

type Panel = 'terms' | 'end' | 'allowance' | 'from' | 'reopen' | 'delete'
const panel = ref<Panel | null>(null)
/** Lets each dialog close itself. */
const showing = (p: Panel) => computed({ get: () => panel.value === p, set: (on) => (panel.value = on ? p : null) })
const [terms, end, allowance, invoicing, reopening, deleting] = [showing('terms'), showing('end'), showing('allowance'), showing('from'), showing('reopen'), showing('delete')]
const form = reactive({ hours: '', end: '', month: '', from: null as string | null })
const toppingUp = ref(false)
const { busy, error, run } = useAction()

function open(p: Panel, month?: MonthLine) {
  Object.assign(form, { hours: short(month?.allowedMinutes ?? 0), end: a.value!.end ?? '', month: month?.month ?? '', from: a.value!.invoicedFrom ?? null })
  error.value = ''
  panel.value = p
}
/** Until a month is closed, it can still turn out that the first ones were invoiced before. */
const canMove = computed(() => !!a.value && can('billing') && a.value.kind !== 'fixed' && !a.value.prepaid && a.value.firstOpen === a.value.start.slice(0, 7) && a.value.start.slice(0, 7) < today().slice(0, 7))
watch(canMove, (now) => {
  if (!now || route.query.invoicing === undefined) return
  open('from') // another page sent them here to say so
  void router.replace({ query: {} })
})
const act = (action: () => Promise<unknown>) =>
  run(async () => {
    await action()
    panel.value = null
    await reload()
  })

function saveAllowance() {
  const minutes = parseTime(form.hours)
  if (minutes === null) error.value = 'Enter hours like 10 or 7:30.' + timeHint(form.hours)
  else void act(() => api.put(path + '/allowance', { month: form.month, minutes }))
}
const invoiceNow = () =>
  run(async () => {
    const { invoice } = await api.post<{ invoice: InvoiceRef }>(path + '/invoice')
    await router.push('/invoices/' + invoice.id)
  })
const asking = ref(false)
const askFor = ref('')
const ask = (w: Window) => {
  askFor.value = w.first
  asking.value = true
}
const asked = async () => {
  await reload()
  keepFocus()
}
const withdrawing = ref(false)
const withdrawn = ref<ExtraRequest | null>(null)
const withdraw = async () => {
  await api.delete('/extra/' + withdrawn.value!.id)
  await reload()
  keepFocus()
}
const reopen = async () => {
  await api.post(path + '/reopen')
  await reload()
}
/** The period under way, which is the one a forecast is about. */
const heading = (w: Window) => (a.value!.balance?.last === w.last && running(w) ? a.value!.balance!.forecast : null)
/** What ending prepaid hours does to them. */
const ending = computed(() => {
  const b = a.value?.prepaid && a.value.balance
  if (!b) return ''
  const left = b.allowedMinutes - b.usedMinutes
  if (left > 0) {
    const longer = form.end && a.value!.prepaid!.blocks.some((x) => x.leftMinutes && x.invoice?.number && (!x.until || x.until > form.end))
    return `${words(left)} ${left === 60 ? 'is' : 'are'} left now. Any that are left on the last day expire.${longer ? ' They were invoiced as lasting longer, so tell the client.' : ''}`
  }
  return left < 0 ? `They are ${words(-left)} over now. To be paid for that, top up from a date before the end.` : 'No hours are left now.'
})
/** Whether it can be deleted, as far as this page can tell. */
const unused = computed(() => !(a.value!.replaces && a.value!.replacedBy) && !a.value!.canReopen && !a.value!.usedMinutes && !a.value!.invoice && !a.value!.prepaid?.blocks.some((b) => b.invoice?.number))
const deletes = computed(() => {
  const draft = a.value!.prepaid?.blocks.some((b) => b.invoice) ? ' The draft invoice for its hours is deleted too.' : ''
  return a.value!.replaces
    ? `It has never been used.${draft} ${a.value!.replaces}, which it took over from, carries on as before and gets the projects back. This cannot be undone.`
    : `It has never been used, so nothing else is affected.${draft} This cannot be undone.`
})
const remove = async () => {
  await api.delete(path)
  await router.push(`/clients/${a.value!.clientId}?tab=agreements`)
}
</script>

<template>
  <PageHeader v-if="!a" title="Agreement" :trail="[['/clients', 'Clients']]" />
  <ErrorNote :message="loadError" />
  <PageLoading v-if="!a && !loadError" />
  <template v-if="a">
    <PageHeader :title="a.name" :trail="[['/clients', 'Clients'], [`/clients/${a.clientId}`, a.clientName]]">
      <template #description>{{ describe(a) }}. Started {{ longDate(a.start) }}{{ a.end ? `, ${a.end < today() ? 'ended' : 'ends'} ${longDate(a.end)}` : '' }}.</template>
      <Button v-if="a.kind !== 'fixed' && !a.prepaid" variant="outline" as-child :class="{ 'max-sm:hidden': can('billing') }"><RouterLink :to="`/agreements/${a.id}/other-terms`">Try other terms</RouterLink></Button>
      <template v-if="can('billing')">
        <Button v-if="a.kind !== 'fixed' && !a.prepaid" variant="outline" @click="open('terms')">Change terms</Button>
        <DropdownMenu>
          <DropdownMenuTrigger as-child><Button variant="outline">More<ChevronDownIcon /></Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end" :collision-padding="12" class="w-48">
            <DropdownMenuItem v-if="a.kind !== 'fixed' && !a.prepaid" class="sm:hidden" @select="router.push(`/agreements/${a.id}/other-terms`)">Try other terms</DropdownMenuItem>
            <DropdownMenuItem @select="open('end')">{{ a.end ? 'Change end date' : 'Set end date' }}</DropdownMenuItem>
            <DropdownMenuItem v-if="canMove" @select="open('from')">First month to invoice</DropdownMenuItem>
            <DropdownMenuItem v-if="a.canReopen" @select="open('reopen')">Reopen {{ monthName(lastClosed) }}</DropdownMenuItem>
            <DropdownMenuItem v-if="unused" variant="destructive" @select="open('delete')">Delete</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button v-if="a.prepaid" @click="toppingUp = true">Top up</Button>
      </template>
    </PageHeader>

    <Card v-if="a.kind === 'fixed'" class="max-w-xl">
      <CardHeader><CardDescription>Price</CardDescription><CardTitle class="text-2xl">{{ money(a.fixedFeePence!) }}</CardTitle></CardHeader>
      <CardContent class="space-y-4">
        <HoursBar v-if="a.estimateMinutes" :used="a.usedMinutes" :allowed="a.estimateMinutes" />
        <p v-else>{{ clock(a.usedMinutes) }} used</p>
        <Button v-if="a.invoice" variant="outline" as-child><RouterLink :to="`/invoices/${a.invoice.id}`">See the invoice</RouterLink></Button>
        <Button v-else-if="can('billing')" :disabled="busy" @click="invoiceNow">Draft the invoice</Button>
        <ErrorNote v-if="!panel" :message="error" />
      </CardContent>
    </Card>

    <PrepaidPanel v-else-if="a.prepaid" :agreement="a" @changed="reload" />
    <div v-else class="sections">
      <EmptyState v-if="!a.windows.length" title="Not started yet" description="Its months appear here once it starts." />
      <Card v-for="w in a.windows" :key="w.first">
        <CardHeader>
          <CardTitle>{{ period(w.first, w.last) }}</CardTitle>
          <CardDescription v-if="measured || w.billedMinutes">{{ result(w) }}</CardDescription>
          <CardAction v-if="w.canAsk && can('billing')"><Button variant="outline" size="sm" :aria-label="`Ask for extra hours in ${period(w.first, w.last)}`" @click="ask(w)">Ask for extra hours</Button></CardAction>
        </CardHeader>
        <CardContent v-if="heading(w)"><ForecastLine :of="heading(w)!" full class="rounded-xl bg-muted/70 px-4 py-3" /></CardContent>
        <CardContent class="grid items-start gap-x-14 gap-y-7" :class="{ 'xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]': measured }">
          <SettlementChart v-if="measured" :window="w" />
          <div class="min-w-0">
            <Table class="max-sm:[&_td]:px-1 max-sm:[&_th]:px-1">
              <TableHeader>
                <TableRow class="hover:bg-transparent">
                  <TableHead class="pl-0">Month</TableHead>
                  <TableHead v-if="a.kind !== 'payg'" class="text-right" :class="{ 'max-sm:hidden': measured }">Fee</TableHead>
                  <TableHead v-if="measured" class="text-right">Allowed</TableHead>
                  <TableHead class="text-right">Used</TableHead>
                  <TableHead v-if="measured" class="text-right">Difference</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-if="w.carriedInMinutes"><TableCell class="pl-0">Carried in</TableCell><TableCell class="max-sm:hidden" /><TableCell colspan="2" /><TableCell class="text-right">{{ signed(-w.carriedInMinutes) }}</TableCell></TableRow>
                <TableRow v-for="m in w.months" :key="m.month">
                  <TableCell class="pl-0 whitespace-normal">{{ monthName(m.month) }}<Badge v-if="m.closed" variant="secondary" class="ml-2 max-sm:hidden">Closed</Badge><span v-if="m.elsewhere" class="ml-2 text-xs text-muted-foreground max-sm:hidden">Invoiced elsewhere</span></TableCell>
                  <TableCell v-if="a.kind !== 'payg'" class="text-right" :class="{ 'max-sm:hidden': measured }">{{ m.elsewhere ? '' : money(m.feePence) }}</TableCell>
                  <TableCell v-if="measured" class="text-right">
                    <template v-if="m.closed || !can('billing')">{{ short(m.allowedMinutes) }}</template>
                    <Button v-else variant="ghost" size="xs" class="-mr-2" :aria-label="`Change the hours allowed in ${monthName(m.month)}, now ${short(m.allowedMinutes)}`" @click="open('allowance', m)">
                      <PencilIcon class="text-muted-foreground max-sm:hidden" /><span class="text-sm font-normal max-sm:underline max-sm:decoration-dotted max-sm:underline-offset-4">{{ short(m.allowedMinutes) }}{{ a.overrides[m.month] === undefined ? '' : '*' }}</span>
                    </Button>
                  </TableCell>
                  <TableCell class="text-right">{{ short(m.usedMinutes) }}</TableCell>
                  <TableCell v-if="measured" class="text-right">{{ signed(m.varianceMinutes) }}</TableCell>
                </TableRow>
                <TableRow v-if="measured" class="border-t-foreground font-semibold hover:bg-transparent">
                  <TableCell class="pl-0 max-sm:whitespace-normal">{{ w.settled ? 'Balance' : 'Balance so far' }}</TableCell><TableCell class="max-sm:hidden" /><TableCell colspan="2" />
                  <TableCell class="text-right">{{ signed(w.balanceMinutes) }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <p v-if="w.months.some((m) => m.elsewhere) && !w.months.every((m) => m.elsewhere)" class="mt-2 text-xs text-muted-foreground">Months before {{ longMonth(a.invoicedFrom!) }} were invoiced elsewhere.{{ measured ? ' Their hours count here.' : '' }}</p>
            <p v-if="w.months.some((m) => a!.overrides[m.month] !== undefined)" class="mt-2 text-xs text-muted-foreground">* Set by hand.</p>
          </div>
          <div v-if="requestsIn(w).length" class="space-y-2" :class="{ 'xl:col-span-2': measured }">
            <ExtraNote v-for="r in requestsIn(w)" :key="r.id" :request="r" :client="a.clientName">
              <template v-if="r.status === 'waiting' && can('billing')" #default><Button variant="outline" size="sm" @click="withdrawn = r; withdrawing = true">Withdraw</Button></template>
            </ExtraNote>
          </div>
        </CardContent>
      </Card>
      <Card v-if="otherRequests.length">
        <CardHeader><CardTitle>Other requests for extra hours</CardTitle></CardHeader>
        <CardContent class="space-y-2"><ExtraNote v-for="r in otherRequests" :key="r.id" :request="r" :client="a.clientName" /></CardContent>
      </Card>

      <Card v-if="a.terms.length > 1">
        <CardHeader><CardTitle>Terms over time</CardTitle></CardHeader>
        <CardContent>
          <Table>
            <TableBody>
              <TableRow v-for="t in a.terms" :key="t.from">
                <TableCell class="pl-0">From {{ longDate(t.from) }}</TableCell>
                <TableCell v-if="a.kind !== 'payg'" class="text-right">{{ money(t.monthlyFeePence) }} a month</TableCell>
                <TableCell v-if="measured" class="text-right">{{ short(t.allowanceMinutes) }} hours</TableCell>
                <TableCell v-if="a.kind !== 'retainer'" class="text-right">{{ money(t.overageRatePence) }} an hour</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>

    <ExtraDialog v-model:open="asking" :agreement="a.id" :client="{ id: a.clientId, name: a.clientName }" :month="askFor" @asked="asked" />
    <ConfirmDialog v-model:open="withdrawing" title="Withdraw this request?" :description="`${a.clientName} can no longer answer it. They still see that you asked.`" confirm="Withdraw request" :action="withdraw" />
    <TermsDialog v-model:open="terms" :agreement="a" :first-open="a.firstOpen" @saved="reload" @stale="reload" />
    <TopUpDialog v-if="a.prepaid" v-model:open="toppingUp" :agreement="a" @saved="reload" @stale="reload" />
    <AppDialog v-model:open="end" title="End date" :description="a.prepaid ? ending : a.kind === 'fixed' ? undefined : 'The agreement settles on its last day, even partway through a month or averaging period.'">
      <form class="space-y-4" @submit.prevent="act(() => api.put(path + '/end', { end: form.end || null }))">
        <FormField v-slot="{ id: field }" label="Last day"><DatePicker :id="field" v-model="form.end" :min="a.start" optional placeholder="No end" /></FormField>
        <p v-if="a.requests.some((r) => r.status === 'waiting')" class="text-sm text-muted-foreground">A date that changes the period {{ a.clientName }} was asked about withdraws the request for extra hours. You can ask again.</p>
        <ErrorNote :message="error" />
        <DialogFooter><Button :disabled="busy">Save end date</Button></DialogFooter>
      </form>
    </AppDialog>
    <AppDialog v-model:open="allowance" :title="form.month ? `Hours allowed in ${monthName(form.month)}` : 'Hours allowed'">
      <form class="space-y-4" @submit.prevent="saveAllowance">
        <TextField v-model="form.hours" label="Hours, for this month only" required />
        <ErrorNote :message="error" />
        <DialogFooter>
          <Button v-if="a.overrides[form.month] !== undefined" type="button" variant="outline" :disabled="busy" @click="act(() => api.put(path + '/allowance', { month: form.month, minutes: null }))">Use the agreed hours</Button>
          <Button :disabled="busy">Save hours</Button>
        </DialogFooter>
      </form>
    </AppDialog>
    <AppDialog v-model:open="invoicing" title="First month to invoice" description="For an agreement that was running, and invoiced, before it was added here.">
      <form class="space-y-4" @submit.prevent="act(() => api.put(path + '/invoiced-from', { month: form.from }))">
        <InvoicedFromField v-model="form.from" :start="a.start" :end="a.end" :counts="a.kind !== 'retainer'" />
        <ErrorNote :message="error" />
        <DialogFooter><Button :disabled="busy">Save</Button></DialogFooter>
      </form>
    </AppDialog>
    <ConfirmDialog
      v-model:open="reopening"
      :title="`Reopen ${longMonth(lastClosed)}?`"
      :description="`Its time can be changed again${a.invoicedFrom === lastClosed ? ', and so can that of the months before it, which were closed with it' : ''}. Its draft invoice is deleted, or keeps a place for it if you have changed that draft or combined it with others. If the invoice has been issued, void it first.`"
      :confirm="`Reopen ${monthName(lastClosed)}`"
      :action="reopen"
    />
    <ConfirmDialog v-model:open="deleting" title="Delete this agreement?" :description="deletes" confirm="Delete agreement" destructive :action="remove" />
  </template>
</template>
