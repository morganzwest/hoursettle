<script setup lang="ts">
import { computed } from 'vue'
import { Card } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { invoiceNumber, longDate, longMonth, money, monthName, short, signed, words } from '../format'
import { invoiceRows, partLabel } from '../invoices'
import type { Invoice, Statement } from '../types'
import CompanyLogo from './CompanyLogo.vue'
import InvoiceStatus from './InvoiceStatus.vue'

// The invoice itself, as it is printed.
const props = defineProps<{ inv: Invoice; logo?: string; portal?: boolean }>()
const title = computed(() => (props.inv.number ? `Invoice ${invoiceNumber(props.inv.number)}` : 'Draft invoice'))
const facts = computed(() => {
  const i = props.inv
  return [
    ['Issued', i.issuedOn && longDate(i.issuedOn)], ['Due', i.dueOn && longDate(i.dueOn)], ['Paid', i.paidOn && longDate(i.paidOn)],
    ['Your reference', i.reference],
  ].filter((f): f is [string, string] => !!f[1])
})
const rows = computed(() => invoiceRows(props.inv))
const hours = computed(() => props.inv.parts.flatMap((p) => {
  if (!p.statement) return []
  const heading = p.statement.settled ? 'How the hours were worked out' : 'Hours so far'
  return { part: p, s: p.statement, heading: props.inv.parts.length > 1 ? `${partLabel(p)}: ${heading[0]!.toLowerCase()}${heading.slice(1)}` : heading }
}))
const sum = (s: Statement, key: 'allowedMinutes' | 'usedMinutes') => s.months.reduce((n, m) => n + m[key], 0)
const owed = computed(() => props.inv.status === 'draft' || (props.inv.status === 'issued' && !props.inv.arriving))
</script>

<template>
<Card boxed class="mx-auto block max-w-4xl p-5 max-[23rem]:p-3.5 sm:p-11 print:max-w-none print:p-0 print:ring-0">
  <header class="mb-6 flex flex-wrap justify-between gap-6 print:flex-nowrap">
    <div>
      <h2 class="flex items-center gap-3 text-xl font-semibold tracking-tight">
        {{ title }}
        <span v-if="inv.status !== 'draft'" :class="{ 'print:hidden': inv.status === 'issued' }"><InvoiceStatus :invoice="inv" :portal="portal" /></span>
      </h2>
      <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-0.5">
        <template v-for="[label, value] in facts" :key="label"><dt class="text-muted-foreground">{{ label }}</dt><dd>{{ value }}</dd></template>
      </dl>
    </div>
    <div class="sm:text-right print:text-right">
      <CompanyLogo v-if="logo" :version="logo" :name="inv.sellerName" class="mb-3 h-10 sm:ml-auto sm:object-right print:ml-auto print:object-right" />
      <p class="font-medium">{{ inv.sellerName }}</p>
      <p class="whitespace-pre-line text-muted-foreground">{{ inv.sellerAddress }}</p>
      <p v-if="inv.taxNumber" class="mt-1.5 text-muted-foreground">{{ inv.taxLabel }} number {{ inv.taxNumber }}</p>
      <p v-if="inv.companyNumber" class="text-muted-foreground">Company number {{ inv.companyNumber }}</p>
    </div>
  </header>
  <div class="mb-6">
    <p class="text-xs text-muted-foreground">To</p>
    <p class="font-medium">{{ inv.buyerName }}</p>
    <p>{{ inv.buyerContact }}</p>
    <p class="whitespace-pre-line">{{ inv.buyerAddress }}</p>
  </div>
  <Table>
    <TableBody>
      <TableRow v-for="(l, i) in rows" :key="i" class="hover:bg-transparent" :class="{ 'font-medium': l.bold, 'text-muted-foreground': l.muted }"><TableCell class="whitespace-normal wrap-anywhere" :class="l.indent ? 'pl-4' : 'pl-0'">{{ l.label }}</TableCell><TableCell class="pr-0 text-right align-top">{{ l.pence === undefined ? '' : money(l.pence) }}</TableCell></TableRow>
      <TableRow v-if="inv.taxRateBasisPoints" class="border-t-foreground/40 hover:bg-transparent"><TableCell class="pl-0">Total before {{ inv.taxLabel }}</TableCell><TableCell class="pr-0 text-right">{{ money(inv.subtotalPence) }}</TableCell></TableRow>
      <TableRow v-if="inv.taxRateBasisPoints" class="hover:bg-transparent"><TableCell class="pl-0">{{ inv.taxLabel }} at {{ inv.taxRateBasisPoints / 100 }}%</TableCell><TableCell class="pr-0 text-right">{{ money(inv.taxPence) }}</TableCell></TableRow>
      <TableRow class="border-t-foreground text-base font-semibold hover:bg-transparent"><TableCell class="pl-0">{{ owed ? 'Total due' : 'Total' }}</TableCell><TableCell class="pr-0 text-right">{{ money(inv.totalPence) }}</TableCell></TableRow>
    </TableBody>
  </Table>

  <p v-if="inv.note" class="mt-4 break-inside-avoid whitespace-pre-line wrap-anywhere">{{ inv.note }}</p>
  <section v-for="{ part, s, heading } in hours" :key="inv.parts.indexOf(part)" class="mt-7 break-inside-avoid">
    <h2 class="mb-1 font-medium">{{ heading }}</h2>
    <Table class="max-sm:[&_td]:px-1 max-sm:[&_td:first-child]:pl-0 max-sm:[&_td:first-child]:whitespace-normal max-sm:[&_td:last-child]:pr-0 max-sm:[&_th]:px-1 max-sm:[&_th:first-child]:pl-0 max-sm:[&_th:last-child]:pr-0">
      <TableHeader>
        <TableRow class="hover:bg-transparent"><TableHead class="pl-0">Month</TableHead><TableHead class="text-right">Allowed</TableHead><TableHead class="text-right">Used</TableHead><TableHead class="pr-0 text-right">Difference</TableHead></TableRow>
      </TableHeader>
      <TableBody>
        <TableRow v-if="s.carriedInMinutes" class="hover:bg-transparent"><TableCell colspan="3" class="pl-0">Unused hours carried in</TableCell><TableCell class="pr-0 text-right">{{ signed(-s.carriedInMinutes) }}</TableCell></TableRow>
        <TableRow v-for="m in s.months" :key="m.month" class="hover:bg-transparent">
          <TableCell class="pl-0">{{ longMonth(m.month) }}</TableCell>
          <TableCell class="text-right">{{ short(m.allowedMinutes) }}</TableCell>
          <TableCell class="text-right">{{ short(m.usedMinutes) }}</TableCell>
          <TableCell class="pr-0 text-right">{{ signed(m.usedMinutes - m.allowedMinutes) }}</TableCell>
        </TableRow>
        <TableRow class="border-t-foreground font-semibold hover:bg-transparent">
          <TableCell class="pl-0">Balance</TableCell>
          <TableCell class="text-right">{{ short(sum(s, 'allowedMinutes')) }}</TableCell>
          <TableCell class="text-right">{{ short(sum(s, 'usedMinutes')) }}</TableCell>
          <TableCell class="pr-0 text-right">{{ signed(s.balanceMinutes) }}</TableCell>
        </TableRow>
      </TableBody>
    </Table>
    <p class="mt-2 text-muted-foreground">
      <template v-if="!s.settled">Hours are averaged until the end of {{ monthName(s.last) }}. Any difference is settled then.</template>
      <template v-else-if="s.waivedMinutes">{{ words(s.waivedMinutes) }} waived, so {{ words(s.billedMinutes) }} charged.</template>
      <template v-else-if="s.carriedOutMinutes">{{ words(s.carriedOutMinutes) }} carried forward.</template>
    </p>
  </section>
  <p v-if="inv.paymentDetails && owed" class="mt-6 break-inside-avoid whitespace-pre-line">{{ inv.paymentDetails }}</p>
</Card>
</template>
