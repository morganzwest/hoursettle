<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import ModalDialog from '../components/ModalDialog.vue'
import SettlementChart from '../components/SettlementChart.vue'
import {
  addDays, clock, describe, hasAllowance, longDate, longMonth, money, monthName, parseMoney, parseTime, short, signed, termsOn, today, words,
} from '../format'
import type { AgreementDetail, InvoiceRef, MonthLine, Window } from '../types'

const props = defineProps<{ id: string }>()
const router = useRouter()
const path = computed(() => '/agreements/' + props.id)
const { data: a, error: loadError, reload } = useLoad(() => api.get<AgreementDetail>(path.value))
watch(path, reload)

const measured = computed(() => !!a.value && hasAllowance(a.value))
const lastClosed = computed(() => (a.value ? addDays(a.value.firstOpen + '-01', -1).slice(0, 7) : ''))
const title = (w: Window) => {
  if (w.first === w.last) return longMonth(w.first)
  const sameYear = w.first.slice(0, 4) === w.last.slice(0, 4)
  return `${sameYear ? monthName(w.first) : longMonth(w.first)} to ${longMonth(w.last)}`
}

function result(w: Window): string {
  if (!w.settled) return `Settles at the end of ${monthName(w.last)}.`
  const parts: string[] = []
  if (w.billedMinutes) parts.push(`${words(w.billedMinutes - w.waivedMinutes)} billed at ${money(w.ratePence)}, ${money(w.amountPence)}.`)
  if (w.waivedMinutes) parts.push(`${words(w.waivedMinutes)} waived: ${w.waivedReason}.`)
  if (w.absorbedMinutes) parts.push(`${words(w.absorbedMinutes)} over, not billed.`)
  if (w.carriedOutMinutes) parts.push(`${words(w.carriedOutMinutes)} carried forward.`)
  if (w.expiredMinutes) parts.push(`${words(w.expiredMinutes)} unused and expired.`)
  return parts.join(' ') || 'Exactly on target.'
}

type Panel = 'terms' | 'end' | 'allowance' | 'reopen' | 'delete'
const panel = ref<Panel | null>(null)
const form = reactive({ from: '', fee: '', hours: '', rate: '', end: '', month: '' })
const { busy, error, run } = useAction()

function open(p: Panel, month?: MonthLine) {
  const now = a.value!
  const terms = termsOn(now, today())
  const firstOpen = now.firstOpen + '-01'
  Object.assign(form, {
    from: firstOpen > now.start ? firstOpen : now.start,
    fee: (terms.monthlyFeePence / 100).toFixed(2),
    hours: short(p === 'allowance' ? (month?.allowedMinutes ?? 0) : terms.allowanceMinutes),
    rate: (terms.overageRatePence / 100).toFixed(2),
    end: now.end ?? '',
    month: month?.month ?? '',
  })
  error.value = ''
  panel.value = p
}
const act = (action: () => Promise<unknown>) =>
  run(async () => {
    await action()
    panel.value = null
    await reload()
  })

function saveTerms() {
  const fee = parseMoney(form.fee)
  const hours = parseTime(form.hours)
  const rate = parseMoney(form.rate)
  if (fee === null || rate === null) error.value = 'Enter money in pounds, like 1000 or 99.50.'
  else if (hours === null) error.value = 'Enter hours like 10 or 7:30.'
  else void act(() => api.post(path.value + '/terms', { from: form.from, monthlyFeePence: fee, allowanceMinutes: hours, overageRatePence: rate }))
}
function saveAllowance() {
  const minutes = parseTime(form.hours)
  if (minutes === null) error.value = 'Enter hours like 10 or 7:30.'
  else void act(() => api.put(path.value + '/allowance', { month: form.month, minutes }))
}
const invoiceNow = () =>
  run(async () => {
    const { invoice } = await api.post<{ invoice: InvoiceRef }>(path.value + '/invoice')
    await router.push('/invoices/' + invoice.id)
  })
const remove = () =>
  run(async () => {
    await api.delete(path.value)
    await router.push('/clients')
  })
</script>

<template>
  <ErrorNote class="mt-7" :message="loadError" />
  <template v-if="a">
    <div class="mt-7 mb-6">
      <p class="mb-1 text-soft">{{ a.clientName }}</p>
      <h1>{{ a.name }}</h1>
      <p class="mt-1.5">
        {{ describe(a) }}. Started {{ longDate(a.start) }}{{ a.end ? `, ${a.end < today() ? 'ended' : 'ends'} ${longDate(a.end)}` : '' }}.
      </p>
      <div class="mt-4 flex flex-wrap gap-2">
        <button v-if="a.kind !== 'fixed'" class="btn btn-quiet" @click="open('terms')">Change terms</button>
        <button class="btn btn-quiet" @click="open('end')">{{ a.end ? 'Change end date' : 'Set end date' }}</button>
        <button v-if="a.canReopen" class="btn btn-quiet" @click="open('reopen')">Reopen {{ monthName(lastClosed) }}</button>
        <button v-if="!a.canReopen && !a.usedMinutes && !a.invoice" class="btn btn-quiet" @click="open('delete')">Delete</button>
      </div>
    </div>

    <section v-if="a.kind === 'fixed'" class="sheet max-w-xl p-5">
      <table class="table mb-4">
        <tbody>
          <tr><td>Price</td><td class="num">{{ money(a.fixedFeePence!) }}</td></tr>
          <tr><td>Time used</td><td class="num">{{ clock(a.usedMinutes) }}{{ a.estimateMinutes ? ` of ${short(a.estimateMinutes)} estimated` : '' }}</td></tr>
        </tbody>
      </table>
      <RouterLink v-if="a.invoice" :to="`/invoices/${a.invoice.id}`" class="link">See the invoice</RouterLink>
      <button v-else class="btn" :disabled="busy" @click="invoiceNow">Draft the invoice</button>
      <ErrorNote v-if="!panel" class="mt-3" :message="error" />
    </section>

    <template v-else>
      <p v-if="!a.windows.length">Nothing to show until it starts.</p>
      <section v-for="w in a.windows" :key="w.first" class="sheet mb-4 p-5">
        <h2 class="text-[1.2rem]">{{ title(w) }}</h2>
        <p class="mb-4 text-soft">{{ measured || w.billedMinutes ? result(w) : '' }}</p>
        <div class="grid items-start gap-x-10 gap-y-6" :class="{ 'md:grid-cols-2': measured }">
          <SettlementChart v-if="measured" :window="w" />
          <div class="overflow-x-auto">
            <table class="table">
              <thead>
                <tr>
                  <th>Month</th>
                  <th v-if="a.kind !== 'payg'" class="num">Fee</th>
                  <th v-if="measured" class="num">Allowed</th>
                  <th class="num">Used</th>
                  <th v-if="measured" class="num">Difference</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="w.carriedInMinutes">
                  <td colspan="4">Carried in</td>
                  <td class="num">{{ signed(-w.carriedInMinutes) }}</td>
                </tr>
                <tr v-for="m in w.months" :key="m.month">
                  <td>{{ monthName(m.month) }}<span v-if="m.closed" class="note ml-1.5">Closed</span></td>
                  <td v-if="a.kind !== 'payg'" class="num">{{ money(m.feePence) }}</td>
                  <td v-if="measured" class="num">
                    <template v-if="m.closed">{{ short(m.allowedMinutes) }}</template>
                    <button v-else class="link" :aria-label="`Change the hours allowed in ${monthName(m.month)}`" @click="open('allowance', m)">
                      {{ short(m.allowedMinutes) }}{{ a.overrides[m.month] === undefined ? '' : '*' }}
                    </button>
                  </td>
                  <td class="num">{{ short(m.usedMinutes) }}</td>
                  <td v-if="measured" class="num">{{ signed(m.varianceMinutes) }}</td>
                </tr>
                <tr v-if="measured" class="total">
                  <td colspan="4">{{ w.settled ? 'Balance' : 'Balance so far' }}</td>
                  <td class="num">{{ signed(w.balanceMinutes) }}</td>
                </tr>
              </tbody>
            </table>
            <p v-if="w.months.some((m) => a!.overrides[m.month] !== undefined)" class="note mt-2">* Set by hand.</p>
          </div>
        </div>
      </section>

      <section v-if="a.terms.length > 1" class="mt-8">
        <h2 class="mb-1">Terms over time</h2>
        <table class="table max-w-xl">
          <tbody>
            <tr v-for="t in a.terms" :key="t.from">
              <td>From {{ longDate(t.from) }}</td>
              <td v-if="a.kind !== 'payg'" class="num">{{ money(t.monthlyFeePence) }} a month</td>
              <td v-if="measured" class="num">{{ short(t.allowanceMinutes) }} hours</td>
              <td v-if="a.kind !== 'retainer'" class="num">{{ money(t.overageRatePence) }} an hour</td>
            </tr>
          </tbody>
        </table>
      </section>
    </template>

    <ModalDialog v-if="panel === 'terms'" title="Change terms" @close="panel = null">
      <form class="space-y-4" @submit.prevent="saveTerms">
        <p class="note">Months already closed keep their old terms. A change partway through a month is shared out by day.</p>
        <label class="label">From<input v-model="form.from" type="date" class="input" :min="a.start" :max="a.end ?? undefined" required /></label>
        <label v-if="a.kind !== 'payg'" class="label">Monthly fee (£)<input v-model="form.fee" class="input" inputmode="decimal" required /></label>
        <label v-if="measured" class="label">Hours a month<input v-model="form.hours" class="input" required /></label>
        <label v-if="a.kind === 'payg' || a.billOverage" class="label">Rate (£ an hour)<input v-model="form.rate" class="input" inputmode="decimal" required /></label>
        <ErrorNote :message="error" />
        <button class="btn" :disabled="busy">Save new terms</button>
      </form>
    </ModalDialog>
    <ModalDialog v-if="panel === 'end'" title="End date" @close="panel = null">
      <form class="space-y-4" @submit.prevent="act(() => api.put(path + '/end', { end: form.end || null }))">
        <p v-if="a.kind !== 'fixed'" class="note">The agreement settles on its last day, even partway through a month or averaging period.</p>
        <label class="label">Last day, or leave empty for no end<input v-model="form.end" type="date" class="input" :min="a.start" /></label>
        <ErrorNote :message="error" />
        <button class="btn" :disabled="busy">Save end date</button>
      </form>
    </ModalDialog>
    <ModalDialog v-if="panel === 'allowance'" :title="`Hours allowed in ${monthName(form.month)}`" @close="panel = null">
      <form class="space-y-4" @submit.prevent="saveAllowance">
        <label class="label">Hours, for this month only<input v-model="form.hours" class="input" required /></label>
        <ErrorNote :message="error" />
        <div class="flex flex-wrap gap-2">
          <button class="btn" :disabled="busy">Save hours</button>
          <button v-if="a.overrides[form.month] !== undefined" type="button" class="btn btn-quiet" :disabled="busy" @click="act(() => api.put(path + '/allowance', { month: form.month, minutes: null }))">
            Use the agreed hours
          </button>
        </div>
      </form>
    </ModalDialog>
    <ModalDialog v-if="panel === 'reopen'" :title="`Reopen ${longMonth(lastClosed)}?`" @close="panel = null">
      <p class="mb-4">Its time can be changed again, and its draft invoice is deleted. If the invoice has been issued, void it first.</p>
      <ErrorNote class="mb-4" :message="error" />
      <button class="btn" :disabled="busy" @click="act(() => api.post(path + '/reopen'))">Reopen {{ monthName(lastClosed) }}</button>
    </ModalDialog>
    <ModalDialog v-if="panel === 'delete'" title="Delete this agreement?" @close="panel = null">
      <p class="mb-4">It has never been used, so nothing else is affected. This cannot be undone.</p>
      <ErrorNote class="mb-4" :message="error" />
      <button class="btn" :disabled="busy" @click="remove">Delete agreement</button>
    </ModalDialog>
  </template>
</template>
