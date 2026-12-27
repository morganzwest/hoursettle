<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { api, useAction } from '../api'
import { parseMoney, parseTime, today } from '../format'
import type { Client, Kind } from '../types'
import ErrorNote from './ErrorNote.vue'

const props = defineProps<{ client: Client }>()
const emit = defineEmits<{ saved: [id: number]; cancel: [] }>()

const kinds: { kind: Kind; name: string; about: string }[] = [
  { kind: 'averaged', name: 'Averaged hours', about: 'Busy and quiet months cancel out, and only the difference is billed.' },
  { kind: 'monthly', name: 'Monthly hours', about: 'A set number of hours. Each month stands alone.' },
  { kind: 'rollover', name: 'Rollover hours', about: 'Unused hours move into the next month.' },
  { kind: 'payg', name: 'Pay as you go', about: 'Every hour is billed.' },
  { kind: 'retainer', name: 'Fixed retainer', about: 'The same fee every month, however long it takes.' },
  { kind: 'fixed', name: 'Fixed price', about: 'One price for the whole project.' },
]

const form = reactive({
  kind: 'averaged' as Kind,
  name: '',
  start: today().slice(0, 8) + '01',
  end: '',
  hours: '10',
  fee: '',
  rate: '',
  windowMonths: 3,
  billOverage: true,
  unused: 'expire' as 'expire' | 'carry' | 'cap',
  cap: '5',
  price: '',
  estimate: '',
})
const has = computed(() => ({
  hours: ['averaged', 'monthly', 'rollover'].includes(form.kind),
  fee: !['payg', 'fixed'].includes(form.kind),
  carry: form.kind === 'averaged' || form.kind === 'rollover',
}))
const needsRate = computed(() => form.kind === 'payg' || (has.value.hours && form.billOverage))

watch(
  () => form.kind,
  (kind) => {
    // Rollover hours always carry, so expiring is not offered.
    if (kind === 'rollover' && form.unused === 'expire') form.unused = 'carry'
  },
)

const { busy, error, run } = useAction()

/** Reads a field, or stops with a message about it. */
function need(value: number | null, message: string): number {
  if (value === null) throw new Error(message)
  return value
}

function submit() {
  let body: object
  try {
    const carrying = form.kind === 'rollover' || (form.kind === 'averaged' && form.unused !== 'expire')
    body = {
      clientId: props.client.id,
      name: form.name,
      kind: form.kind,
      start: form.start,
      end: form.end || null,
      windowMonths: form.windowMonths,
      billOverage: form.billOverage,
      carryUnused: carrying,
      carryCapMinutes: carrying && form.unused === 'cap' ? need(parseTime(form.cap), 'Enter the cap in hours, like 5.') : null,
      terms: {
        from: form.start,
        monthlyFeePence: has.value.fee ? need(parseMoney(form.fee), 'Enter the monthly fee in pounds, like 1000.') : 0,
        allowanceMinutes: has.value.hours ? need(parseTime(form.hours), 'Enter the hours a month, like 10.') : 0,
        overageRatePence: needsRate.value ? need(parseMoney(form.rate), 'Enter the hourly rate in pounds, like 100.') : 0,
      },
      fixedFeePence: form.kind === 'fixed' ? need(parseMoney(form.price), 'Enter the price in pounds, like 3500.') : 0,
      estimateMinutes: form.kind === 'fixed' && form.estimate ? need(parseTime(form.estimate), 'Enter the estimate in hours, like 40.') : null,
    }
  } catch (e) {
    error.value = (e as Error).message
    return
  }
  return run(async () => emit('saved', (await api.post<{ id: number }>('/agreements', body)).id))
}
</script>

<template>
  <form class="space-y-4" @submit.prevent="submit">
    <fieldset>
      <legend class="label mb-1.5">Type</legend>
      <div class="grid gap-2 sm:grid-cols-2">
        <label
          v-for="k in kinds"
          :key="k.kind"
          class="cursor-pointer rounded-[5px] border border-rule px-3 py-2 has-checked:border-ink has-checked:bg-wash has-checked:shadow-[inset_0_0_0_1px_var(--ink)] has-focus-visible:outline-2 has-focus-visible:outline-under"
        >
          <input v-model="form.kind" type="radio" name="kind" :value="k.kind" class="sr-only" />
          <span class="font-semibold">{{ k.name }}</span>
          <span class="note block">{{ k.about }}</span>
        </label>
      </div>
    </fieldset>
    <label class="label">Name, such as Support or Website build<input v-model="form.name" class="input" maxlength="100" required /></label>
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="label">Starts<input v-model="form.start" type="date" class="input" required /></label>
      <label class="label">Last day, if you know it<input v-model="form.end" type="date" class="input" :min="form.start" /></label>
      <label v-if="has.fee" class="label">Monthly fee (£)<input v-model="form.fee" class="input" inputmode="decimal" required /></label>
      <label v-if="has.hours" class="label">Hours a month<input v-model="form.hours" class="input" required /></label>
      <template v-if="form.kind === 'fixed'">
        <label class="label">Price (£)<input v-model="form.price" class="input" inputmode="decimal" required /></label>
        <label class="label">Estimated hours, if any<input v-model="form.estimate" class="input" /></label>
      </template>
    </div>
    <label v-if="form.kind === 'averaged'" class="label">
      Average over
      <select v-model="form.windowMonths" class="input">
        <option v-for="n in 11" :key="n" :value="n + 1">{{ n + 1 }} months</option>
      </select>
    </label>
    <div class="grid gap-4 sm:grid-cols-2">
      <label v-if="has.hours" class="label">
        Hours over
        <select v-model="form.billOverage" class="input">
          <option :value="true">Bill them</option>
          <option :value="false">Record them, but do not bill</option>
        </select>
      </label>
      <label v-if="needsRate" class="label">{{ has.hours ? 'Rate for hours over (£ an hour)' : 'Rate (£ an hour)' }}<input v-model="form.rate" class="input" inputmode="decimal" required /></label>
      <label v-if="has.carry" class="label">
        Unused hours
        <select v-model="form.unused" class="input">
          <option v-if="form.kind === 'averaged'" value="expire">Expire</option>
          <option value="carry">Carry forward</option>
          <option value="cap">Carry forward, up to a cap</option>
        </select>
      </label>
      <label v-if="has.carry && form.unused === 'cap'" class="label">Most hours to carry<input v-model="form.cap" class="input" required /></label>
    </div>
    <p class="note">You can change the fee, hours and rate later. The type{{ form.kind === 'averaged' ? ', averaging period' : '' }} and what happens to extra or unused hours stay fixed.</p>
    <ErrorNote :message="error" />
    <div class="flex gap-2">
      <button class="btn" :disabled="busy">Add agreement</button>
      <button type="button" class="btn btn-quiet" @click="emit('cancel')">Cancel</button>
    </div>
  </form>
</template>
