<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import SettlementChart from '../components/SettlementChart.vue'
import { clock, dayMonth, describe, hasAllowance, invoiceNumber, longMonth, money, monthName, parseTime, short, words } from '../format'
import type { InvoiceRef, MonthEnd, MonthEndItem } from '../types'

const { data, error: loadError, reload } = useLoad(async () => {
  const list = await api.get<MonthEnd>('/month-end')
  // Open the first one waiting, so there is always a next step in view.
  open.value ??= list.items.find((i) => !i.closed)?.agreement.id ?? 0
  return list
})
const open = ref<number | null>(null)
const waiting = computed(() => data.value?.items.filter((i) => !i.closed).length ?? 0)

const waive = reactive({ on: false, time: '', reason: '' })
const waived = computed(() => (waive.on ? (parseTime(waive.time) ?? 0) : 0))

function toggle(i: MonthEndItem) {
  open.value = open.value === i.agreement.id ? 0 : i.agreement.id
  reset()
}
function reset() {
  Object.assign(waive, { on: false, time: '', reason: '' })
  error.value = ''
}
function startWaiving(i: MonthEndItem) {
  Object.assign(waive, { on: true, time: clock(i.window.billedMinutes), reason: '' })
}

const hasChart = (i: MonthEndItem) => hasAllowance(i.agreement)
const span = (i: MonthEndItem) =>
  i.window.first === i.month ? monthName(i.month) : `${monthName(i.window.first)} to ${monthName(i.month)}`
const used = (i: MonthEndItem) => i.window.months.reduce((n, m) => n + m.usedMinutes, 0)
const allowed = (i: MonthEndItem) => i.window.months.reduce((n, m) => n + m.allowedMinutes, i.window.carriedInMinutes)

/** Minutes left to charge after anything being waived in the open review. */
const charged = (i: MonthEndItem) => Math.max(0, i.window.billedMinutes - (open.value === i.agreement.id ? waived.value : 0))
const overage = (i: MonthEndItem) =>
  i.closed ? i.window.amountPence : Math.floor((charged(i) * i.window.ratePence + 30) / 60)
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

const { busy, error, run } = useAction()
const done = ref<{ text: string; invoice: InvoiceRef | null } | null>(null)

const close = (i: MonthEndItem) =>
  run(async () => {
    const { invoice } = await api
      .post<{ invoice: InvoiceRef | null }>(`/agreements/${i.agreement.id}/close`, {
        month: i.month,
        usedMinutes: i.line.usedMinutes,
        balanceMinutes: i.window.balanceMinutes,
        waiveMinutes: waived.value,
        reason: waive.on ? waive.reason : '',
      })
      .catch(async (e) => {
        await reload()
        throw e
      })
    done.value = { text: `${i.agreement.clientName}: ${monthName(i.month)} is closed.`, invoice }
    open.value = null
    reset()
    await reload()
  })
</script>

<template>
  <div class="mt-7 mb-4">
    <h1>{{ data ? longMonth(data.month) : 'Month end' }}</h1>
    <p v-if="data?.items.length" class="mt-1 text-soft">
      {{ waiting ? `${waiting} left to close.` : 'Everything is closed.' }}
    </p>
  </div>
  <ErrorNote :message="loadError" />
  <p v-if="done" role="status" class="mb-3">
    {{ done.text }}
    <RouterLink v-if="done.invoice" :to="`/invoices/${done.invoice.id}`" class="link font-medium">See the draft invoice</RouterLink>
    <template v-else>There was nothing to charge.</template>
  </p>

  <p v-if="data && !data.items.length">
    Months appear here once they have finished. <RouterLink to="/clients" class="link">Add a client and an agreement</RouterLink> to get started.
  </p>
  <ul v-else-if="data" class="sheet divide-y divide-faint">
    <li v-for="i in data.items" :key="i.agreement.id">
      <div
        class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-4 px-4 py-3 md:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)_minmax(0,1.2fr)_5.5rem]"
        :class="{ 'text-soft': i.closed }"
      >
        <div>
          <RouterLink :to="`/agreements/${i.agreement.id}`" class="font-semibold hover:underline">{{ i.agreement.clientName }}</RouterLink>
          <p class="note">{{ describe(i.agreement, i.month + '-01') }}</p>
        </div>
        <div class="max-md:hidden">
          {{ short(used(i)) }}{{ hasChart(i) ? ` of ${short(allowed(i))}` : '' }} hours
          <p class="note">{{ span(i) }}</p>
        </div>
        <div class="text-right max-md:hidden">
          {{ money(total(i)) }}
          <p class="note">{{ outcome(i) }}</p>
        </div>
        <div class="justify-self-end">
          <template v-if="i.closed">
            <RouterLink v-if="i.invoice" :to="`/invoices/${i.invoice.id}`" class="link">{{
              i.invoice.number ? invoiceNumber(i.invoice.number) : 'Draft'
            }}</RouterLink>
            <span v-else>Closed</span>
          </template>
          <button v-else class="btn btn-quiet" :aria-expanded="open === i.agreement.id" @click="toggle(i)">
            {{ open === i.agreement.id ? 'Hide' : 'Review' }}
          </button>
        </div>
      </div>

      <div v-if="open === i.agreement.id && !i.closed" class="border-t border-faint bg-wash px-4 py-5">
        <div class="grid gap-x-10 gap-y-7 md:grid-cols-2">
          <div v-if="hasChart(i)">
            <h2 class="mb-2">{{ i.window.settled ? 'How it settled' : 'Where it stands' }}</h2>
            <SettlementChart :window="i.window" />
          </div>
          <div>
            <h2 class="mb-1">{{ monthName(i.month) }} invoice</h2>
            <table class="table mb-4">
              <tbody>
                <tr v-if="i.line.feePence">
                  <td>Monthly fee</td>
                  <td class="num">{{ money(i.line.feePence) }}</td>
                </tr>
                <tr v-if="i.window.billedMinutes">
                  <td>
                    <template v-if="charged(i)">{{ words(charged(i)) }}{{ hasChart(i) ? ' over' : '' }}, at {{ money(i.window.ratePence) }}</template>
                    <template v-else>Nothing charged for extra hours</template>
                    <p v-if="hasChart(i)" class="note">{{ short(used(i)) }} used, {{ short(allowed(i)) }} allowed</p>
                    <p v-if="waived" class="note">{{ words(waived) }} waived</p>
                  </td>
                  <td class="num">{{ money(overage(i)) }}</td>
                </tr>
                <tr v-if="total(i)" class="total text-[1.1rem]">
                  <td>Total before tax</td>
                  <td class="num">{{ money(total(i)) }}</td>
                </tr>
                <tr v-else>
                  <td>Nothing to charge this month.</td>
                </tr>
              </tbody>
            </table>
            <form class="space-y-3" @submit.prevent="close(i)">
              <div v-if="waive.on" class="grid grid-cols-[6rem_minmax(0,1fr)] gap-3">
                <label class="label">Time to waive<input v-model="waive.time" class="input" required /></label>
                <label class="label">Reason, kept private<input v-model="waive.reason" class="input" maxlength="500" required /></label>
              </div>
              <ErrorNote :message="error" />
              <div class="flex flex-wrap gap-2">
                <button class="btn" :disabled="busy">Close {{ monthName(i.month) }}</button>
                <button v-if="waive.on" type="button" class="btn btn-quiet" @click="waive.on = false">Charge it after all</button>
                <button v-else-if="i.window.billedMinutes && hasChart(i)" type="button" class="btn btn-quiet" @click="startWaiving(i)">Waive overage</button>
              </div>
              <p class="note">This locks {{ monthName(i.month) }}'s time{{ total(i) ? ' and drafts the invoice' : '' }}. You can reopen it later.</p>
            </form>
          </div>
        </div>

        <details class="mt-5">
          <summary class="font-medium">Time counted in {{ monthName(i.month) }}: {{ clock(i.line.usedMinutes) }}</summary>
          <p v-if="!i.time.length" class="note mt-2">No billable time was logged.</p>
          <table v-else class="table mt-1">
            <tbody>
              <tr v-for="t in i.time" :key="t.id">
                <td class="whitespace-nowrap">{{ dayMonth(t.workedOn) }}</td>
                <td>
                  {{ t.description }}
                  <p class="note">{{ t.userName }}, {{ t.projectName }}{{ t.late ? '. Added after its own month closed' : '' }}</p>
                </td>
                <td class="num">{{ clock(t.minutes) }}</td>
              </tr>
            </tbody>
          </table>
        </details>
      </div>
    </li>
  </ul>
</template>
