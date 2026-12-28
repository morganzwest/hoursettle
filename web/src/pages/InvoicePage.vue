<script setup lang="ts">
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useAction, useLoad } from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceStatus from '../components/InvoiceStatus.vue'
import { invoiceNumber, longDate, longMonth, money, monthName, short, signed, words } from '../format'
import { can } from '../session'
import type { Invoice, InvoiceStatus as Status } from '../types'

const props = defineProps<{ id: string }>()
const path = '/invoices/' + props.id
const { data: inv, error: loadError, reload } = useLoad(() => api.get<Invoice>(path))
watch(inv, (i) => {
  // Browsers offer this as the name when saving a PDF.
  if (i) document.title = `${i.number ? `Invoice ${invoiceNumber(i.number)}` : 'Draft invoice'}, ${i.buyerName}`
})

const { busy, error, run } = useAction()
const voiding = ref(false)
const issue = () => run(async () => { await api.post(path + '/issue'); await reload() })
const change = async (status: Status) => {
  await api.put(path + '/status', { status })
  await reload()
}
const mark = (status: Status) => run(() => change(status))
const print = () => window.print()

const sum = (key: 'allowedMinutes' | 'usedMinutes') => inv.value!.statement!.months.reduce((n, m) => n + m[key], 0)
</script>

<template>
  <ErrorNote :message="loadError" />
  <template v-if="inv">
    <div v-if="can('billing') || inv.status !== 'draft'" class="mx-auto mb-4 flex max-w-3xl flex-wrap items-center justify-end gap-2 print:hidden">
      <p v-if="inv.status === 'draft'" class="mr-auto max-w-md text-sm text-muted-foreground">
        Issuing gives it a number and today's date. To change the hours, <RouterLink :to="`/agreements/${inv.agreementId}`" class="underline underline-offset-4">reopen the month</RouterLink>.
      </p>
      <Button v-if="inv.status === 'draft'" :disabled="busy" @click="issue">Issue invoice</Button>
      <template v-else>
        <Button variant="outline" @click="print">Print or save PDF</Button>
        <template v-if="can('billing')">
          <Button v-if="inv.status === 'issued'" variant="outline" @click="voiding = true">Void</Button>
          <Button v-if="inv.status === 'paid'" variant="outline" :disabled="busy" @click="mark('issued')">Mark as unpaid</Button>
          <Button v-if="inv.status === 'issued'" :disabled="busy" @click="mark('paid')">Mark as paid</Button>
        </template>
      </template>
      <ErrorNote class="w-full" :message="error" />
    </div>

    <Card class="mx-auto block max-w-3xl p-6 sm:p-10 print:max-w-none print:p-0 print:ring-0">
      <header class="mb-8 flex flex-wrap justify-between gap-6 print:flex-nowrap">
        <div>
          <h1 class="flex items-center gap-3 text-2xl font-semibold tracking-tight">
            {{ inv.number ? `Invoice ${invoiceNumber(inv.number)}` : 'Draft invoice' }}
            <span v-if="inv.status !== 'draft'" :class="{ 'print:hidden': inv.status === 'issued' }"><InvoiceStatus :invoice="inv" /></span>
          </h1>
          <p v-if="inv.issuedOn" class="mt-1 text-muted-foreground">Issued {{ longDate(inv.issuedOn) }}, due {{ longDate(inv.dueOn!) }}</p>
        </div>
        <div class="sm:text-right print:text-right">
          <p class="font-medium">{{ inv.sellerName }}</p>
          <p class="whitespace-pre-line text-muted-foreground">{{ inv.sellerAddress }}</p>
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
          <TableRow v-for="(l, i) in inv.lines" :key="i" class="hover:bg-transparent"><TableCell class="pl-0 whitespace-normal">{{ l.description }}</TableCell><TableCell class="pr-0 text-right">{{ money(l.amountPence) }}</TableCell></TableRow>
          <TableRow v-if="inv.taxRateBasisPoints" class="hover:bg-transparent"><TableCell class="pl-0">{{ inv.taxLabel }} at {{ inv.taxRateBasisPoints / 100 }}%</TableCell><TableCell class="pr-0 text-right">{{ money(inv.taxPence) }}</TableCell></TableRow>
          <TableRow class="border-t-foreground text-base font-semibold hover:bg-transparent"><TableCell class="pl-0">Total due</TableCell><TableCell class="pr-0 text-right">{{ money(inv.totalPence) }}</TableCell></TableRow>
        </TableBody>
      </Table>

      <section v-if="inv.statement" class="mt-9 break-inside-avoid">
        <h2 class="mb-1 font-medium">{{ inv.statement.settled ? 'How the hours were worked out' : 'Hours so far' }}</h2>
        <Table>
          <TableHeader>
            <TableRow class="hover:bg-transparent"><TableHead class="pl-0">Month</TableHead><TableHead class="text-right">Allowed</TableHead><TableHead class="text-right">Used</TableHead><TableHead class="pr-0 text-right">Difference</TableHead></TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="inv.statement.carriedInMinutes" class="hover:bg-transparent"><TableCell colspan="3" class="pl-0">Unused hours carried in</TableCell><TableCell class="pr-0 text-right">{{ signed(-inv.statement.carriedInMinutes) }}</TableCell></TableRow>
            <TableRow v-for="m in inv.statement.months" :key="m.month" class="hover:bg-transparent">
              <TableCell class="pl-0">{{ longMonth(m.month) }}</TableCell>
              <TableCell class="text-right">{{ short(m.allowedMinutes) }}</TableCell>
              <TableCell class="text-right">{{ short(m.usedMinutes) }}</TableCell>
              <TableCell class="pr-0 text-right">{{ signed(m.usedMinutes - m.allowedMinutes) }}</TableCell>
            </TableRow>
            <TableRow class="border-t-foreground font-semibold hover:bg-transparent">
              <TableCell class="pl-0">Balance</TableCell>
              <TableCell class="text-right">{{ short(sum('allowedMinutes')) }}</TableCell>
              <TableCell class="text-right">{{ short(sum('usedMinutes')) }}</TableCell>
              <TableCell class="pr-0 text-right">{{ signed(inv.statement.balanceMinutes) }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p class="mt-2 text-muted-foreground">
          <template v-if="!inv.statement.settled">Hours are averaged until the end of {{ monthName(inv.statement.last) }}. Any difference is settled then.</template>
          <template v-else-if="inv.statement.waivedMinutes">{{ words(inv.statement.waivedMinutes) }} waived, so {{ words(inv.statement.billedMinutes) }} charged.</template>
          <template v-else-if="inv.statement.carriedOutMinutes">{{ words(inv.statement.carriedOutMinutes) }} carried forward.</template>
        </p>
      </section>
      <p v-if="inv.paymentDetails" class="mt-8 break-inside-avoid whitespace-pre-line">{{ inv.paymentDetails }}</p>
    </Card>
    <ConfirmDialog v-model:open="voiding" :title="`Void invoice ${invoiceNumber(inv.number ?? 0)}?`" description="This cannot be undone. The number stays used." confirm="Void invoice" destructive :action="() => change('void')" />
  </template>
</template>
