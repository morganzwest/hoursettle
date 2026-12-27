<script setup lang="ts">
import { useRouter } from 'vue-router'
import { api, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import { invoiceNumber, longDate, longMonth, money } from '../format'
import type { InvoiceSummary } from '../types'

const router = useRouter()
const { data: invoices, error } = useLoad(() => api.get<InvoiceSummary[]>('/invoices'))
const status = (i: InvoiceSummary) =>
  ({ draft: 'Draft', issued: i.overdue ? 'Overdue' : 'Issued', paid: 'Paid', void: 'Void' })[i.status]
</script>

<template>
  <h1 class="mt-7 mb-4">Invoices</h1>
  <ErrorNote :message="error" />
  <p v-if="invoices && !invoices.length">Closing a month drafts its invoice here. <RouterLink to="/month-end" class="link">Go to month end</RouterLink></p>
  <div v-else-if="invoices" class="sheet overflow-x-auto px-4 py-1">
    <table class="table">
      <thead>
        <tr><th>Invoice</th><th>Client</th><th class="max-sm:hidden">For</th><th class="max-sm:hidden">Due</th><th>Status</th><th class="num">Total</th></tr>
      </thead>
      <tbody>
        <tr v-for="i in invoices" :key="i.id" class="cursor-pointer hover:bg-wash" :class="{ 'text-soft': i.status === 'void' }" @click="router.push(`/invoices/${i.id}`)">
          <td><RouterLink :to="`/invoices/${i.id}`" class="link font-medium" @click.stop>{{ i.number ? invoiceNumber(i.number) : 'Draft' }}</RouterLink></td>
          <td>{{ i.clientName }}</td>
          <td class="max-sm:hidden">{{ i.agreementName }}{{ i.month ? `, ${longMonth(i.month)}` : '' }}</td>
          <td class="whitespace-nowrap max-sm:hidden">{{ i.dueOn ? longDate(i.dueOn) : '' }}</td>
          <td :class="{ 'font-semibold text-over-text': i.overdue }">{{ status(i) }}</td>
          <td class="num" :class="{ 'line-through': i.status === 'void' }">{{ money(i.totalPence) }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
