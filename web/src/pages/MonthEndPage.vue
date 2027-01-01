<script setup lang="ts">
import { ChevronDownIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, useTemplateRef } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Table, TableBody, TableCell, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useAction, useLoad } from '../api'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ExtraNote from '../components/ExtraNote.vue'
import MonthWeeks from '../components/MonthWeeks.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import SettlementChart from '../components/SettlementChart.vue'
import { need } from '../components/terms'
import TextField from '../components/TextField.vue'
import { addMonths, clock, dayMonth, describe, hasAllowance, invoiceNumber, listed, longMonth, money, monthName, parseTime, short, timeHint, waive as without, words } from '../format'
import type { InvoiceRef, MonthEnd, MonthEndItem } from '../types'

const { data, error: loadError, reload } = useLoad(async () => {
  const list = await api.get<MonthEnd>('/month-end')
  // Open the first one waiting, so there is always a next step in view.
  if (open.value === null) begin(list.items.find((i) => !i.closed))
  if (list.items.length && list.items.every((i) => i.closed)) show.value = 'closed'
  return list
})
const open = ref<number | null>(null)
const show = ref<'open' | 'closed'>('open')
const waiting = computed(() => data.value?.items.filter((i) => !i.closed) ?? [])
const closed = computed(() => data.value?.items.filter((i) => i.closed) ?? [])
const shown = computed(() => (show.value === 'open' ? waiting.value : closed.value))

const { busy, error, run } = useAction()
const waive = reactive({ on: false, time: '', reason: '' })
const waived = computed(() => (waive.on ? (parseTime(waive.time) ?? 0) : 0))

function toggle(i: MonthEndItem) {
  begin(open.value === i.agreement.id ? undefined : i)
  error.value = ''
}
/** Opens one to review. What was waived before it was reopened is offered again. */
function begin(i?: MonthEndItem) {
  open.value = i?.agreement.id ?? 0
  const before = i?.window.billedMinutes ? i.waivedBefore : undefined
  Object.assign(waive, before ? { on: true, time: clock(Math.min(before.minutes, i!.window.billedMinutes)), reason: before.reason } : { on: false, time: '', reason: '' })
}
async function startWaiving(i: MonthEndItem) {
  // Hours the client agreed to are the last to be let off.
  const open = i.window.parts.filter((p) => !p.agreed).reduce((n, p) => n + p.minutes, 0)
  Object.assign(waive, { on: true, time: clock(open || i.window.billedMinutes), reason: '' })
  await nextTick()
  document.querySelector<HTMLElement>('#waive input')?.focus()
}
async function stopWaiving() {
  waive.on = false
  await nextTick()
  document.getElementById('waive-start')?.focus()
}
/** The first month it has, and long over, so perhaps somebody invoiced it before. */
const early = (i: MonthEndItem) => i.month < data.value!.month && i.month === i.agreement.start.slice(0, 7)

const hasChart = (i: MonthEndItem) => hasAllowance(i.agreement)
/** The months whose time a close settles: more than one if some were invoiced elsewhere. */
const settling = (i: MonthEndItem) => i.window.months.filter((m) => !m.closed)
const counted = (i: MonthEndItem) => {
  const first = settling(i)[0]!.month
  return `${first === i.month ? '' : `${monthName(first)} to `}${monthName(i.month)}: ${clock(settling(i).reduce((n, m) => n + m.usedMinutes, 0))}`
}
const months = (a: string, b: string) => (a === b ? longMonth(a) : `${longMonth(a)} to ${longMonth(b)}`)
/** Months in a row are named by the first and the last. */
const runs = (list: string[]) => {
  const out: [string, string][] = []
  for (const m of list) {
    const run = out.at(-1)
    if (run && addMonths(run[1] + '-01', 1).startsWith(m)) run[1] = m
    else out.push([m, m])
  }
  return listed(out.map(([a, b]) => months(a, b)))
}
const span = (i: MonthEndItem) =>
  i.window.first === i.month ? monthName(i.month) : `${monthName(i.window.first)} to ${monthName(i.month)}`
const used = (i: MonthEndItem) => i.window.months.reduce((n, m) => n + m.usedMinutes, 0)
const allowed = (i: MonthEndItem) => i.window.months.reduce((n, m) => n + m.allowedMinutes, i.window.carriedInMinutes)

/** What is left to charge after anything being waived in the open review. */
const charged = (i: MonthEndItem) => (i.closed || open.value !== i.agreement.id ? i.window.parts : without(i.window.parts, waived.value))
const overage = (i: MonthEndItem) => charged(i).reduce((sum, p) => sum + p.amountPence, 0)
const answered = (i: MonthEndItem) => i.requests.some((r) => r.status !== 'withdrawn')
const total = (i: MonthEndItem) => i.line.feePence + overage(i)

function outcome(i: MonthEndItem): string {
  const w = i.window
  if (i.agreement.kind === 'retainer') return 'Fee only'
  if (i.agreement.kind === 'payg') return `At ${money(w.ratePence)} an hour`
  if (!w.settled) {
    const now = w.balanceMinutes
    const state = now > 0 ? `${words(now)} over so far` : now < 0 ? `${words(-now)} under so far` : 'Even so far'
    return `${state}, settles in ${monthName(w.last)}`
  }
  if (w.billedMinutes) return `${words(w.billedMinutes)} over`
  if (w.absorbedMinutes) return `${words(w.absorbedMinutes)} over, not billed`
  if (w.carriedOutMinutes) return `${words(w.carriedOutMinutes)} carried forward`
  if (w.expiredMinutes) return `${words(w.expiredMinutes)} unused`
  return 'Exactly on target'
}

type Drafted = InvoiceRef & { joined?: boolean; fixed?: boolean; hidden?: boolean; kept?: boolean }
const done = ref<{ text: string; invoice: Drafted | null } | null>(null)
const said = useTemplateRef<HTMLElement>('said')

const close = (i: MonthEndItem) =>
  i.blocked || busy.value || run(async () => {
    // Or all of it would be charged.
    if (waive.on) need(parseTime(waive.time), 'Enter the time to waive, like 1:30 or 2.' + timeHint(waive.time))
    const { invoice } = await api
      .post<{ invoice: Drafted | null }>(`/agreements/${i.agreement.id}/close`, {
        month: i.month,
        usedMinutes: i.line.usedMinutes,
        balanceMinutes: i.window.balanceMinutes,
        waiveMinutes: waived.value,
        amountPence: i.window.amountPence,
        reason: waive.on ? waive.reason : '',
      })
      .catch(async (e) => {
        await reload()
        throw e
      })
    done.value = { text: `${i.agreement.clientName}: ${monthName(i.month)} is closed${i.agreement.invoicedFrom === i.month ? ', with the months before it' : ''}${invoice?.joined ? ', and on the draft that was waiting' : ''}.${invoice?.fixed ? ' The percentage discount there does not cover it.' : ''}${invoice?.kept ? ' Its discounts of a fixed amount are as they were.' : ''}${invoice?.hidden ? ' It is hidden from the portal, as the one before it was.' : ''}`, invoice }
    open.value = null
    await reload()
    said.value?.focus() // the button has gone
  })
</script>

<template>
  <PageHeader :title="data ? longMonth(data.month) : 'Month end'" tab="Month end, Hoursettle">
    <template v-if="data?.items.length" #description>{{ waiting.length ? `${waiting.length} ${waiting.length === 1 ? 'agreement' : 'agreements'} left to close, worth ${money(waiting.reduce((n, i) => n + total(i), 0))} before tax.` : 'Everything is closed.' }}</template>
  </PageHeader>
  <ErrorNote :message="loadError" />
  <PageLoading v-if="!data && !loadError" />
  <p v-if="done" ref="said" role="status" tabindex="-1" class="outline-none focus-visible:ring-3 focus-visible:ring-ring/50 mb-6 flex flex-wrap items-center gap-x-3 rounded-xl bg-muted/70 px-4 py-3 text-sm">
    {{ done.text }}
    <RouterLink v-if="done.invoice" :to="`/invoices/${done.invoice.id}`" class="font-medium underline underline-offset-4">See the draft invoice</RouterLink>
    <template v-else>There was nothing to charge.</template>
  </p>

  <EmptyState v-if="data && !data.items.length && !data.uninvoiced.length" title="Nothing to close" description="Months appear here once they have finished.">
    <Button as-child><RouterLink to="/clients">Go to clients</RouterLink></Button>
  </EmptyState>
  <Tabs v-else-if="data?.items.length" v-model="show">
    <TabsList><TabsTrigger value="open">To close {{ waiting.length }}</TabsTrigger><TabsTrigger value="closed">Closed {{ closed.length }}</TabsTrigger></TabsList>
    <TabsContent :key="show" :value="show" class="divide-y border-y">
    <p v-if="!shown.length" class="py-8 text-muted-foreground">{{ show === 'open' ? 'Nothing is left to close.' : 'Nothing is closed yet.' }}</p>
    <section v-for="i in shown" :key="i.agreement.id">
      <div class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-5 py-4.5 text-sm md:grid-cols-[minmax(0,1.5fr)_minmax(0,1.05fr)_minmax(0,1fr)_6.5rem_6.5rem]">
        <div>
          <RouterLink :to="`/agreements/${i.agreement.id}`" class="font-medium wrap-anywhere hover:underline">{{ i.agreement.clientName }}, {{ i.agreement.name }}</RouterLink>
          <p class="text-xs text-pretty text-muted-foreground">{{ describe(i.agreement, i.month + '-01') }}</p>
        </div>
        <div class="max-md:hidden">
          <span class="lg:whitespace-nowrap">{{ short(used(i)) }}{{ hasChart(i) ? ` of ${short(allowed(i))}` : '' }} hours</span>
          <p class="text-xs text-pretty text-muted-foreground">{{ span(i) }}</p>
        </div>
        <p class="max-md:hidden lg:truncate" :title="outcome(i)">{{ outcome(i) }}</p>
        <span class="text-right text-base font-medium max-md:hidden">{{ money(total(i)) }}</span>
        <div class="justify-self-end">
          <template v-if="i.closed">
            <Button v-if="i.invoice" variant="outline" size="sm" as-child><RouterLink :to="`/invoices/${i.invoice.id}`">{{ i.invoice.number ? invoiceNumber(i.invoice.number) : 'Draft' }}</RouterLink></Button>
            <Button v-else-if="i.voided" variant="ghost" size="sm" class="text-destructive" as-child><RouterLink :to="`/invoices/${i.voided.id}`">Not invoiced</RouterLink></Button>
            <Badge v-else variant="secondary">Closed</Badge>
          </template>
          <Button v-else variant="outline" size="sm" :aria-expanded="open === i.agreement.id" @click="toggle(i)">
            {{ open === i.agreement.id ? 'Hide' : 'Review' }}<ChevronDownIcon class="transition-transform" :class="{ 'rotate-180': open === i.agreement.id }" />
          </Button>
        </div>
      </div>

      <div v-if="open === i.agreement.id && !i.closed" class="pt-2 pb-9">
        <div class="grid gap-x-14 gap-y-9 lg:grid-cols-2">
          <div v-if="hasChart(i)">
            <h2 class="mb-4 text-[1.0625rem] font-semibold">{{ i.window.settled ? 'How it settled' : 'Where it stands' }}</h2>
            <SettlementChart :window="i.window" hours />
            <p v-if="i.window.months.some((m) => m.elsewhere)" class="mt-2 text-xs text-muted-foreground">Months before {{ longMonth(i.agreement.invoicedFrom!) }} were invoiced elsewhere. Their hours count here.</p>
          </div>
          <div>
            <h2 class="mb-1.5 text-[1.0625rem] font-semibold">{{ monthName(i.month) }} invoice</h2>
            <Table class="mb-4">
              <TableBody>
                <TableRow v-if="i.line.feePence" class="hover:bg-transparent">
                  <TableCell class="pl-0">Monthly fee</TableCell>
                  <TableCell class="pr-0 text-right">{{ money(i.line.feePence) }}</TableCell>
                </TableRow>
                <TableRow v-if="i.window.billedMinutes" class="hover:bg-transparent">
                  <TableCell class="px-0 whitespace-normal" colspan="2">
                    <p v-for="(p, n) in charged(i)" :key="n" class="flex justify-between gap-4"><span>{{ words(p.minutes) }}{{ hasChart(i) ? ' over' : '' }}{{ p.agreed ? ', agreed' : answered(i) ? ', not agreed' : '' }}, at {{ money(p.ratePence) }}</span><span class="shrink-0">{{ money(p.amountPence) }}</span></p>
                    <p v-if="!charged(i).length" class="flex justify-between gap-4"><span>Nothing charged for extra hours</span><span class="shrink-0">{{ money(0) }}</span></p>
                    <p v-if="hasChart(i)" class="text-xs text-muted-foreground">{{ short(used(i)) }} used, {{ short(allowed(i)) }} allowed</p>
                    <p v-if="waived" class="text-xs text-muted-foreground">{{ words(waived) }} waived</p>
                  </TableCell>
                </TableRow>
                <TableRow v-if="total(i)" class="text-xl font-semibold tracking-tight hover:bg-transparent">
                  <TableCell class="pl-0">Total before tax</TableCell>
                  <TableCell class="pr-0 text-right">{{ money(total(i)) }}</TableCell>
                </TableRow>
                <TableRow v-else class="hover:bg-transparent"><TableCell class="pl-0">Nothing to charge this month.</TableCell></TableRow>
              </TableBody>
            </Table>
            <div v-if="i.requests.length" class="mb-5 space-y-2"><ExtraNote v-for="r in i.requests" :key="r.id" :request="r" :client="i.agreement.clientName" /></div>
            <form class="space-y-4" @submit.prevent="close(i)">
              <div v-if="waive.on" id="waive" class="grid grid-cols-[7rem_minmax(0,1fr)] gap-x-3 gap-y-1.5">
                <TextField v-model="waive.time" label="Time to waive" required />
                <TextField v-model="waive.reason" label="Reason, kept private" maxlength="500" required />
                <p v-if="i.waivedBefore" class="col-span-full text-xs text-muted-foreground">{{ words(i.waivedBefore.minutes) }} {{ i.waivedBefore.minutes === 60 ? 'was' : 'were' }} waived when this month was closed before.</p>
              </div>
              <p v-if="i.empty" class="rounded-xl bg-muted/70 px-4 py-3 text-sm">
                <span class="font-medium">No billable time is logged for {{ runs(i.empty.months) }}.</span> {{ words(i.empty.allowedMinutes) }} {{ i.empty.allowedMinutes === 60 ? 'counts' : 'count' }} as unused because of that, which can lower what is charged {{ i.empty.now ? (i.empty.later ? 'now and later' : 'now') : 'later' }}. If there was any, <RouterLink to="/import?kind=time" class="underline underline-offset-4">import it</RouterLink> before you close this.
              </p>
              <MonthWeeks :id="`weeks-${i.agreement.id}`" :item="i" />
              <ErrorNote :message="error" />
              <div class="flex flex-wrap gap-2">
                <Button :aria-disabled="i.blocked || busy" :aria-describedby="i.blocked ? `weeks-${i.agreement.id}` : undefined">Close {{ monthName(i.month) }}</Button>
                <Button v-if="waive.on" type="button" variant="outline" @click="stopWaiving">Charge it after all</Button>
                <Button v-else-if="i.window.billedMinutes && hasChart(i)" id="waive-start" type="button" variant="outline" @click="startWaiving(i)">Waive overage</Button>
              </div>
              <p class="text-xs text-muted-foreground">This locks {{ monthName(i.month) }}'s time{{ i.agreement.invoicedFrom === i.month ? ' and that of the months before it' : '' }}{{ i.agreement.invoicedFrom === i.month && total(i) ? ',' : '' }}{{ total(i) ? ' and drafts the invoice' : '' }}. You can reopen it later.<template v-if="i.window.settled && i.requests.some((r) => r.status === 'waiting')">{{ ` ${i.agreement.clientName} can then no longer answer.` }}</template></p>
              <p v-if="early(i)" class="text-xs text-muted-foreground">Invoiced before you used Hoursettle? <RouterLink :to="`/agreements/${i.agreement.id}?invoicing`" class="underline underline-offset-4">Choose the first month to invoice here</RouterLink>.</p>
            </form>
          </div>
        </div>

        <Collapsible class="mt-6">
          <CollapsibleTrigger as-child>
            <Button variant="ghost" size="sm" class="-ml-3">Time counted in {{ counted(i) }}<ChevronDownIcon /></Button>
          </CollapsibleTrigger>
          <CollapsibleContent>
            <p v-if="!i.time.length" class="mt-2 text-sm text-muted-foreground">No billable time was logged.</p>
            <Table v-else class="mt-1">
              <TableBody>
                <TableRow v-for="t in i.time" :key="t.id">
                  <TableCell class="align-top">{{ dayMonth(t.workedOn) }}</TableCell>
                  <TableCell class="whitespace-normal">
                    {{ t.description }}
                    <p class="text-xs text-muted-foreground">{{ t.userName }}, {{ t.projectName }}{{ t.late ? '. Added after its own month closed' : '' }}</p>
                  </TableCell>
                  <TableCell class="text-right align-top">{{ clock(t.minutes) }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </CollapsibleContent>
        </Collapsible>
      </div>
    </section>
    </TabsContent>
  </Tabs>
  <template v-if="data?.uninvoiced.length">
    <h2 class="mt-12 mb-3 text-[1.0625rem] font-semibold">Voided, and not invoiced again</h2>
    <div class="divide-y border-y">
      <div v-for="u in data.uninvoiced" :key="`${u.agreementId} ${u.name}`" class="flex items-center justify-between gap-4 py-3 text-sm">
        <RouterLink :to="`/agreements/${u.agreementId}`" class="min-w-0 font-medium wrap-anywhere hover:underline">{{ u.clientName }}, {{ u.name }}</RouterLink>
        <Button variant="ghost" size="sm" as-child><RouterLink :to="`/invoices/${u.invoice.id}`">{{ invoiceNumber(u.invoice.number!) }}</RouterLink></Button>
      </div>
    </div>
  </template>
</template>
