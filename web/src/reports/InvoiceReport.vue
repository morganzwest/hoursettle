<script setup lang="ts">
import { computed } from 'vue'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import EmptyState from '../components/EmptyState.vue'
import MonthChart from '../components/MonthChart.vue'
import StatStrip from '../components/StatStrip.vue'
import StatTile from '../components/StatTile.vue'
import { money, roughMoney, today } from '../format'
import type { InvoiceReport } from '../types'

const props = defineProps<{ report: InvoiceReport }>()
const lateness = ['Not due yet', '1 to 30 days late', '31 to 60', '61 to 90', 'Over 90']
const late = computed(() => props.report.owedTotal.totalPence - props.report.owedTotal.latePence[0]!)
/** With more months than fit, the latest ones. */
const months = computed(() => props.report.months.slice(-18).map((m) => ({ month: m.month, value: m.subtotalPence })))
</script>

<template>
  <EmptyState v-if="!report.count && !report.owed.length" title="No invoices" description="None were issued between these dates, and nothing is owed." />
  <div v-else class="space-y-3">
    <StatStrip>
      <StatTile label="Invoiced" :value="roughMoney(report.subtotalPence)" :note="`${report.count} before tax`" />
      <StatTile label="Tax" :value="roughMoney(report.taxPence)" />
      <StatTile label="Paid" :value="roughMoney(report.paidPence)" :note="`of ${roughMoney(report.totalPence)} with tax`" />
      <StatTile label="Usually paid in" :value="report.daysToPay === null ? 'None paid' : `${report.daysToPay} ${report.daysToPay === 1 ? 'day' : 'days'}`" />
      <StatTile label="Unpaid today" :value="roughMoney(report.owedTotal.totalPence)" :note="late ? `${roughMoney(late)} late` : 'none late'" />
    </StatStrip>
    <div v-if="report.count" class="grid items-start gap-3 xl:grid-cols-5">
      <Card class="gap-1 xl:col-span-3">
        <CardHeader><CardTitle>Invoiced to each client</CardTitle></CardHeader>
        <CardContent>
          <Table>
            <TableHeader><TableRow><TableHead>Client</TableHead><TableHead class="text-right max-sm:hidden">Invoices</TableHead><TableHead class="text-right">Before tax</TableHead><TableHead class="text-right max-md:hidden">Tax</TableHead><TableHead class="text-right max-sm:hidden">Total</TableHead><TableHead class="text-right max-md:hidden">Paid</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-for="c in report.clients" :key="c.clientId">
                <TableCell class="whitespace-normal"><RouterLink :to="`/clients/${c.clientId}?tab=invoices`" class="font-medium hover:underline">{{ c.name }}</RouterLink></TableCell>
                <TableCell class="text-right max-sm:hidden">{{ c.count }}</TableCell><TableCell class="text-right font-medium">{{ money(c.subtotalPence) }}</TableCell><TableCell class="text-right max-md:hidden">{{ money(c.taxPence) }}</TableCell>
                <TableCell class="text-right max-sm:hidden">{{ money(c.totalPence) }}</TableCell><TableCell class="text-right max-md:hidden">{{ money(c.paidPence) }}</TableCell>
              </TableRow>
            </TableBody>
            <TableFooter>
              <TableRow><TableCell>Total</TableCell><TableCell class="text-right max-sm:hidden">{{ report.count }}</TableCell><TableCell class="text-right">{{ money(report.subtotalPence) }}</TableCell><TableCell class="text-right max-md:hidden">{{ money(report.taxPence) }}</TableCell><TableCell class="text-right max-sm:hidden">{{ money(report.totalPence) }}</TableCell><TableCell class="text-right max-md:hidden">{{ money(report.paidPence) }}</TableCell></TableRow>
            </TableFooter>
          </Table>
        </CardContent>
      </Card>
      <Card v-if="months.length > 1" class="xl:col-span-2">
        <CardHeader><CardTitle>Invoiced each month</CardTitle></CardHeader>
        <CardContent class="overflow-x-auto"><MonthChart label="Invoiced each month" :points="months" :format="roughMoney" :finished="months.at(-1)!.month < today().slice(0, 7)" /></CardContent>
      </Card>
    </div>
    <Card v-if="report.owed.length" class="gap-1">
      <CardHeader><CardTitle>Unpaid today</CardTitle><CardDescription>Whenever it was issued, with tax.</CardDescription></CardHeader>
      <CardContent>
        <Table>
          <TableHeader><TableRow><TableHead>Client</TableHead><TableHead v-for="l in lateness" :key="l" class="text-right max-md:hidden">{{ l }}</TableHead><TableHead class="text-right md:hidden">Late</TableHead><TableHead class="text-right">Total</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="o in report.owed" :key="o.clientId">
              <TableCell class="whitespace-normal"><RouterLink :to="`/clients/${o.clientId}?tab=invoices`" class="font-medium hover:underline">{{ o.name }}</RouterLink></TableCell>
              <TableCell v-for="(p, i) in o.latePence" :key="i" class="text-right max-md:hidden" :class="{ 'text-over-text': i > 0 }">{{ p ? money(p) : '' }}</TableCell>
              <TableCell class="text-right text-over-text md:hidden">{{ o.totalPence > o.latePence[0]! ? money(o.totalPence - o.latePence[0]!) : '' }}</TableCell>
              <TableCell class="text-right font-medium">{{ money(o.totalPence) }}</TableCell>
            </TableRow>
          </TableBody>
          <TableFooter>
            <TableRow><TableCell>Total</TableCell><TableCell v-for="(p, i) in report.owedTotal.latePence" :key="i" class="text-right max-md:hidden">{{ p ? money(p) : '' }}</TableCell><TableCell class="text-right md:hidden">{{ late ? money(late) : '' }}</TableCell><TableCell class="text-right">{{ money(report.owedTotal.totalPence) }}</TableCell></TableRow>
          </TableFooter>
        </Table>
      </CardContent>
    </Card>
  </div>
</template>
