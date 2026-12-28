<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useLoad } from '../api'
import AppSelect from '../components/AppSelect.vue'
import CostsDialog from '../components/CostsDialog.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import StatStrip from '../components/StatStrip.vue'
import StatTile from '../components/StatTile.vue'
import { listed, money, monthRange, period, roughMoney, short, today, words } from '../format'
import type { Profit, ProfitRow } from '../types'

// Whole months, and finished ones first, since this month is only partly in.
const month = (away: number) => monthRange(today(), away)[0].slice(0, 7)
const year = Number(today().slice(0, 4))
const spans = {
  year: { label: 'Last 12 months', months: [month(-12), month(-1)] },
  quarter: { label: 'Last 3 months', months: [month(-3), month(-1)] },
  last: { label: 'Last month', months: [month(-1), month(-1)] },
  now: { label: 'This month so far', months: [month(0), month(0)] },
  this: { label: 'This year so far', months: [`${year}-01`, month(0)] },
  before: { label: 'Last year', months: [`${year - 1}-01`, `${year - 1}-12`] },
}
type Span = keyof typeof spans
const span = ref<Span>('year')
const options = (Object.keys(spans) as Span[]).map((value) => ({ value, label: spans[value].label }))
const { data: profit, error, reload } = useLoad(() => {
  const [from, to] = spans[span.value].months
  return api.get<Profit>(`/profit?from=${from}&to=${to}`)
})
/** The figures on the page are still those of the months chosen before. */
const old = computed(() => !!profit.value && [profit.value.from, profit.value.to].some((d, i) => d.slice(0, 7) !== spans[span.value].months[i]))
watch(span, reload)

const costing = ref(false)
const minus = (pence: number, format: (pence: number) => string) => format(pence).replace('-', '−')
const margin = (r: ProfitRow) => (r.uncostedMinutes || r.invoicedPence <= 0 ? '' : `${Math.round((r.profitPence / r.invoicedPence) * 100)}%`.replace('-', '−'))
const gaps = (r: ProfitRow) =>
  [
    r.openMonths && `${r.openMonths} ${r.openMonths === 1 ? 'month' : 'months'} not invoiced yet`,
    r.movedMonths && `${r.movedMonths} ${r.movedMonths === 1 ? 'month' : 'months'} invoiced elsewhere`,
    r.fixedPence && `${money(r.fixedPence)} fixed price not invoiced yet`,
    r.fixedElsewherePence && `${money(r.fixedElsewherePence)} fixed price invoiced in other months`,
    r.fixedOverlapPence && `${money(r.fixedOverlapPence)} fixed price also worked on in other months`,
    r.prepaidPence && `${money(r.prepaidPence)} of prepaid hours not invoiced yet`,
    r.prepaidElsewhere && 'prepaid hours invoiced in other months',
    r.prepaidOverlap && 'prepaid hours invoiced for use in other months as well',
    r.unsettled && 'hours over that are charged after these months',
    r.earlier && 'a charge that also covers hours worked before these months',
  ].filter(Boolean)
const missing = (r: ProfitRow) => [r.uncostedMinutes && `${words(r.uncostedMinutes)} with no cost`, ...gaps(r)].filter(Boolean).join(', ').replace(/^./, (c) => c.toUpperCase())
const noCost = computed(() => profit.value?.noCost ?? [])
const uncosted = computed(() => noCost.value.reduce((n, p) => n + p.minutes, 0))
const names = computed(() => listed(noCost.value.length > 3 ? [...noCost.value.slice(0, 2).map((p) => p.name), `${noCost.value.length - 2} others`] : noCost.value.map((p) => p.name)))
</script>

<template>
  <PageHeader title="Profit" description="What each client was invoiced, less what people's time cost. Only admins can see this page.">
    <Button v-if="profit?.anyCosts" variant="outline" @click="costing = true">Costs per hour</Button>
  </PageHeader>
  <ErrorNote :message="error" class="mb-3" />
  <Skeleton v-if="!profit && !error" class="h-14 rounded-xl" />
  <EmptyState v-else-if="profit && !profit.anyCosts" title="Start with what an hour costs you" description="Give each person one figure: pay, tax, pension and holidays for a year, divided by the hours they work. Profit is then what a client was invoiced, less the time spent on them. Only admins ever see these figures.">
    <Button @click="costing = true">Set costs per hour</Button>
  </EmptyState>
  <div v-else-if="profit" class="space-y-3">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <AppSelect v-model="span" :options="options" class="w-44" aria-label="Months" />
      <p v-if="!old" class="text-muted-foreground">{{ period(profit.from, profit.to) }}</p>
    </div>
    <div v-if="!error" class="space-y-3 transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old">
    <StatStrip>
      <StatTile label="Invoiced" :value="roughMoney(profit.total.invoicedPence)" note="before tax" />
      <StatTile label="Cost of time" :value="roughMoney(profit.total.costPence)" />
      <StatTile label="Profit" :value="minus(profit.total.profitPence, roughMoney)" :bad="profit.total.profitPence < 0" />
      <StatTile label="Margin" :value="margin(profit.total) || 'Not known'" />
      <StatTile label="Hours" :value="short(profit.total.minutes)" />
    </StatStrip>
    <p v-if="gaps(profit.total).length" class="px-0.5 text-sm text-muted-foreground">Not everything falls in these months: {{ listed(gaps(profit.total) as string[]) }}.</p>
    <div v-if="uncosted" class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-xl border bg-muted/50 py-1.5 pr-1.5 pl-3.5 text-sm">
      <p>{{ words(uncosted) }} by {{ names }} {{ uncosted === 60 || uncosted === 1 ? 'has' : 'have' }} no cost, so profit looks higher than it is.</p>
      <Button size="sm" @click="costing = true">Set the cost</Button>
    </div>
    <Card v-if="profit.clients.length" class="gap-0 py-1">
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Client</TableHead><TableHead class="text-right max-md:hidden">Hours</TableHead><TableHead class="text-right max-md:hidden">Invoiced</TableHead>
              <TableHead class="text-right max-md:hidden">Cost</TableHead><TableHead class="text-right">Profit</TableHead><TableHead class="text-right">Margin</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <template v-for="r in profit.clients" :key="r.clientId ?? 0">
            <TableRow class="max-md:border-0">
              <TableCell class="align-top whitespace-normal">
                <RouterLink v-if="r.clientId" :to="`/clients/${r.clientId}`" class="font-medium hover:underline">{{ r.name }}</RouterLink><span v-else class="font-medium">Internal work</span>
                <p v-if="missing(r)" class="text-xs text-muted-foreground max-md:hidden">{{ missing(r) }}</p>
              </TableCell>
              <TableCell class="text-right align-top max-md:hidden">{{ short(r.minutes) }}</TableCell>
              <TableCell class="text-right align-top max-md:hidden">{{ r.clientId ? money(r.invoicedPence) : '' }}</TableCell>
              <TableCell class="text-right align-top max-md:hidden">{{ money(r.costPence) }}</TableCell>
              <TableCell class="text-right align-top font-medium" :class="{ 'text-over-text': r.profitPence < 0 }">{{ minus(r.profitPence, money) }}</TableCell>
              <TableCell class="text-right align-top" :class="{ 'text-over-text': r.profitPence < 0 }">{{ margin(r) }}</TableCell>
            </TableRow>
            <!-- Phones have no room for this beside the figures. -->
            <TableRow class="hover:bg-transparent md:hidden">
              <TableCell colspan="6" class="pt-0 text-xs whitespace-normal text-muted-foreground">
                {{ short(r.minutes) }} hours. {{ money(r.invoicedPence) }} less {{ money(r.costPence) }}
                <p v-if="missing(r)">{{ missing(r) }}</p>
              </TableCell>
            </TableRow>
            </template>
            <TableRow class="border-t-foreground font-semibold hover:bg-transparent">
              <TableCell>Total</TableCell>
              <TableCell class="text-right max-md:hidden">{{ short(profit.total.minutes) }}</TableCell>
              <TableCell class="text-right max-md:hidden">{{ money(profit.total.invoicedPence) }}</TableCell>
              <TableCell class="text-right max-md:hidden">{{ money(profit.total.costPence) }}</TableCell>
              <TableCell class="text-right" :class="{ 'text-over-text': profit.total.profitPence < 0 }">{{ minus(profit.total.profitPence, money) }}</TableCell>
              <TableCell class="text-right" :class="{ 'text-over-text': profit.total.profitPence < 0 }">{{ margin(profit.total) }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>
    <EmptyState v-else title="Nothing in these months" />
    </div>
  </div>
  <CostsDialog v-model:open="costing" @changed="reload" />
</template>
