<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import { invoiceNumber, longDate, longMonth, money, monthName, short, signed, words } from '../format'
import type { Invoice, InvoiceStatus } from '../types'

const props = defineProps<{ id: string }>()
const path = computed(() => '/invoices/' + props.id)
const { data: inv, error: loadError, reload } = useLoad(() => api.get<Invoice>(path.value))
watch(path, reload)
watch(inv, (i) => {
  // Browsers offer this as the name when saving a PDF.
  if (i) document.title = `${i.number ? `Invoice ${invoiceNumber(i.number)}` : 'Draft invoice'}, ${i.buyerName}`
})

const { busy, error, run } = useAction()
const voiding = ref(false)
const issue = () => run(async () => { await api.post(path.value + '/issue'); await reload() })
const mark = (status: InvoiceStatus) =>
  run(async () => {
    await api.put(path.value + '/status', { status })
    voiding.value = false
    await reload()
  })
const print = () => window.print()

const sum = (key: 'allowedMinutes' | 'usedMinutes') => inv.value!.statement!.months.reduce((n, m) => n + m[key], 0)
</script>

<template>
  <ErrorNote class="mt-7" :message="loadError" />
  <template v-if="inv">
    <div class="mx-auto mt-6 mb-4 flex max-w-2xl flex-wrap items-center gap-2 print:hidden">
      <RouterLink to="/invoices" class="link mr-auto">All invoices</RouterLink>
      <button v-if="inv.status === 'draft'" class="btn" :disabled="busy" @click="issue">Issue invoice</button>
      <template v-else>
        <button class="btn btn-quiet" @click="print">Print or save PDF</button>
        <button v-if="inv.status === 'issued'" class="btn" :disabled="busy" @click="mark('paid')">Mark as paid</button>
        <button v-if="inv.status === 'issued' && !voiding" class="btn btn-quiet" @click="voiding = true">Void</button>
        <button v-if="inv.status === 'paid'" class="btn btn-quiet" :disabled="busy" @click="mark('issued')">Mark as unpaid</button>
      </template>
      <div v-if="voiding" class="flex w-full flex-wrap items-center gap-2">
        <span>Voiding cannot be undone. The number stays used.</span>
        <button class="btn" :disabled="busy" @click="mark('void')">Void this invoice</button>
        <button class="btn btn-quiet" @click="voiding = false">Keep it</button>
      </div>
      <p v-if="inv.status === 'draft'" class="note w-full">
        Issuing gives it a number and today's date. To change the hours, <RouterLink :to="`/agreements/${inv.agreementId}`" class="link">reopen the month</RouterLink>.
      </p>
      <ErrorNote class="w-full" :message="error" />
    </div>

    <article class="sheet mx-auto max-w-2xl p-6 sm:p-10 print:max-w-none print:border-0 print:p-0">
      <header class="mb-8 flex flex-wrap justify-between gap-6">
        <div>
          <h1>{{ inv.number ? `Invoice ${invoiceNumber(inv.number)}` : 'Draft invoice' }}</h1>
          <p v-if="inv.issuedOn" class="note mt-1">Issued {{ longDate(inv.issuedOn) }}, due {{ longDate(inv.dueOn!) }}</p>
          <p v-if="inv.status === 'paid' || inv.status === 'void'" class="mt-1 font-semibold">{{ inv.status === 'paid' ? 'Paid' : 'Void' }}</p>
          <p v-else-if="inv.overdue" class="mt-1 font-semibold text-over-text print:hidden">Overdue</p>
        </div>
        <div class="text-right">
          <b class="font-semibold">{{ inv.sellerName }}</b>
          <p class="note whitespace-pre-line">{{ inv.sellerAddress }}</p>
        </div>
      </header>
      <div class="mb-6">
        <p class="note">To</p>
        <b class="font-semibold">{{ inv.buyerName }}</b>
        <p>{{ inv.buyerContact }}</p>
        <p class="whitespace-pre-line">{{ inv.buyerAddress }}</p>
      </div>
      <table class="table">
        <tbody>
          <tr v-for="(l, i) in inv.lines" :key="i"><td>{{ l.description }}</td><td class="num">{{ money(l.amountPence) }}</td></tr>
          <tr v-if="inv.taxRateBasisPoints"><td>{{ inv.taxLabel }} at {{ inv.taxRateBasisPoints / 100 }}%</td><td class="num">{{ money(inv.taxPence) }}</td></tr>
          <tr class="total text-[1.15rem]"><td>Total due</td><td class="num">{{ money(inv.totalPence) }}</td></tr>
        </tbody>
      </table>

      <section v-if="inv.statement" class="mt-9 break-inside-avoid">
        <h2 class="mb-1">{{ inv.statement.settled ? 'How the hours were worked out' : 'Hours so far' }}</h2>
        <table class="table">
          <thead><tr><th>Month</th><th class="num">Allowed</th><th class="num">Used</th><th class="num">Difference</th></tr></thead>
          <tbody>
            <tr v-if="inv.statement.carriedInMinutes"><td colspan="3">Unused hours carried in</td><td class="num">{{ signed(-inv.statement.carriedInMinutes) }}</td></tr>
            <tr v-for="m in inv.statement.months" :key="m.month">
              <td>{{ longMonth(m.month) }}</td>
              <td class="num">{{ short(m.allowedMinutes) }}</td>
              <td class="num">{{ short(m.usedMinutes) }}</td>
              <td class="num">{{ signed(m.usedMinutes - m.allowedMinutes) }}</td>
            </tr>
            <tr class="total">
              <td>Balance</td>
              <td class="num">{{ short(sum('allowedMinutes')) }}</td>
              <td class="num">{{ short(sum('usedMinutes')) }}</td>
              <td class="num">{{ signed(inv.statement.balanceMinutes) }}</td>
            </tr>
          </tbody>
        </table>
        <p class="note mt-2">
          <template v-if="!inv.statement.settled">Hours are averaged until the end of {{ monthName(inv.statement.last) }}. Any difference is settled then.</template>
          <template v-else-if="inv.statement.waivedMinutes">{{ words(inv.statement.waivedMinutes) }} waived, so {{ words(inv.statement.billedMinutes) }} charged.</template>
          <template v-else-if="inv.statement.carriedOutMinutes">{{ words(inv.statement.carriedOutMinutes) }} carried forward.</template>
        </p>
      </section>
      <p v-if="inv.paymentDetails" class="mt-8 break-inside-avoid whitespace-pre-line">{{ inv.paymentDetails }}</p>
    </article>
  </template>
</template>
