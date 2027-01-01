<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { FieldLegend, FieldSet } from '@/components/ui/field'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { api, useAction } from '../api'
import { addDays, addMonths, lastsUntil, longDate, longMonth, money, moneyHint, parseMoney, parseTime, timeHint, today, words } from '../format'
import type { Ending, OtherTerms } from '../types'
import AppSelect from './AppSelect.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import InvoicedFromField from './InvoicedFromField.vue'
import { kinds, lasting, need, readTerms, typed, type TermsForm } from './terms'
import TermsFields from './TermsFields.vue'
import TextField from './TextField.vue'

const props = defineProps<{
  client: { id: number }
  /** Terms to begin with. */
  terms?: OtherTerms
  /** The agreement this one takes over from, and the first day it can. */
  replaces?: { id: number; name: string; from: string; end: string | null; asked: boolean; invoicedFrom?: string }
}>()
const emit = defineEmits<{ saved: [id: number]; cancel: [] }>()

const form = reactive<TermsForm & { name: string; start: string; end: string; price: string; months: number | null; invoicedFrom: string | null }>({
  kind: 'averaged', hours: '10', fee: '', rate: '', windowMonths: 3, billOverage: true, unused: 'expire', cap: '5',
  ...(props.terms && typed(props.terms)),
  name: props.replaces?.name ?? '',
  start: props.replaces?.from ?? today().slice(0, 8) + '01',
  end: '',
  price: '',
  months: null,
  invoicedFrom: null,
})
/** It may have been running, and invoiced, before it was added here. */
const running = computed(() => !props.replaces && !prepaid.value && form.start.slice(0, 7) < today().slice(0, 7))
const prepaid = computed(() => form.kind === 'prepaid')
/** Prepaid hours start to run out at once, so not from the first of the month. */
const first = today().slice(0, 8) + '01'
watch(prepaid, (now) => {
  if (!props.replaces && form.start === (now ? first : today())) form.start = now ? today() : first
})
const until = computed(() => {
  const last = form.months ? lastsUntil(form.start, form.months) : ''
  return last ? `Until ${longDate(form.end && form.end < last ? form.end : last)}.` : undefined
})
const { busy, error, run } = useAction()
/** The old one's last day, and whether it had one by then anyway. */
const lastDay = computed(() => addDays(form.start, -1))
const over = computed(() => !!props.replaces?.end && props.replaces.end <= lastDay.value)
/** What ending the old agreement then settles, with the time so far. */
const ending = ref<Ending>()
let asked = 0
watch(lastDay, async (on) => {
  const mine = ++asked
  ending.value = undefined
  if (!props.replaces || over.value) return
  const answer = await api.get<Ending>(`/agreements/${props.replaces.id}/ending?on=${on}`).catch(() => undefined) // saving says what is wrong with it
  if (mine === asked) ending.value = answer
}, { immediate: true })
/** The first month to invoice that it takes from the old one, unless that only says that none of the old one is. */
const inherited = computed(() => {
  const { invoicedFrom: month, end } = props.replaces ?? {}
  if (!month || month <= form.start.slice(0, 7) || (over.value && end && addMonths(end.slice(0, 7) + '-01', 1).startsWith(month))) return ''
  return longMonth(month)
})
const settling = computed(() => {
  const e = ending.value
  if (!e) return ''
  const so = 'With the time logged so far, it settles '
  if (e.billedMinutes) return `${so}with ${words(e.billedMinutes)} to bill, ${money(e.amountPence)}.`
  if (e.absorbedMinutes) return `${so}${words(e.absorbedMinutes)} over, which are not billed.`
  return e.expiredMinutes ? `${so}with ${words(e.expiredMinutes)} unused, which expire.` : ''
})

const submit = () =>
  run(async () => {
    const common = { clientId: props.client.id, name: form.name, kind: form.kind, start: form.start, end: form.end || null, replaces: props.replaces?.id ?? null }
    let body: object
    if (prepaid.value) {
      const minutes = need(parseTime(form.hours), 'Enter the hours bought, like 50.' + timeHint(form.hours))
      const pricePence = need(parseMoney(form.price), 'Enter the price in pounds, like 4250, or 0 for no invoice.' + moneyHint(form.price))
      body = { ...common, block: { minutes, pricePence, from: form.start, months: form.months } }
    } else {
      const { kind: _, monthlyFeePence, allowanceMinutes, overageRatePence, ...rest } = readTerms(form)
      body = { ...common, ...rest, terms: { from: form.start, monthlyFeePence, allowanceMinutes, overageRatePence }, invoicedFrom: running.value ? form.invoicedFrom : null }
    }
    emit('saved', (await api.post<{ id: number }>('/agreements', body)).id)
  })
</script>

<template>
  <form class="space-y-4" @submit.prevent="submit">
    <FieldSet>
      <FieldLegend variant="label">Type</FieldLegend>
      <RadioGroup v-model="form.kind" class="grid gap-2 sm:grid-cols-2">
        <label
          v-for="k in kinds"
          :key="k.kind"
          class="flex cursor-pointer gap-2.5 rounded-lg border p-2.5 transition-colors hover:bg-muted/50 has-data-[state=checked]:border-primary has-data-[state=checked]:bg-muted/50"
        >
          <RadioGroupItem :value="k.kind" class="mt-0.5" />
          <span>
            <span class="font-medium">{{ k.name }}</span>
            <span class="block text-xs text-muted-foreground">{{ k.about }}</span>
          </span>
        </label>
      </RadioGroup>
    </FieldSet>
    <TextField v-model="form.name" label="Name" placeholder="Support" maxlength="100" required />
    <div class="grid gap-4 sm:grid-cols-2">
      <FormField v-slot="{ id }" label="Starts"><DatePicker :id="id" v-model="form.start" /></FormField>
      <FormField v-slot="{ id }" label="Last day"><DatePicker :id="id" v-model="form.end" :min="form.start" optional placeholder="No end" /></FormField>
      <template v-if="prepaid">
        <TextField v-model="form.hours" label="Hours" required />
        <TextField v-model="form.price" label="Price (£)" hint="Before tax. 0 drafts no invoice." inputmode="decimal" required />
        <FormField v-slot="{ id, hintId }" label="Use within" :hint="until"><AppSelect :id="id" v-model="form.months" :aria-describedby="hintId" :options="lasting" /></FormField>
      </template>
      <InvoicedFromField v-if="running" v-model="form.invoicedFrom" class="sm:col-span-2" :start="form.start" :end="form.end" :counts="form.kind !== 'retainer'" />
      <TermsFields v-if="!prepaid" v-model="form" />
    </div>
    <p v-if="replaces" class="rounded-xl bg-muted/70 px-4 py-3">
      <template v-if="over">{{ replaces.name }} {{ replaces.end! < today() ? 'ended' : 'ends' }} on {{ longDate(replaces.end!) }}. Its projects move to this one.{{ replaces.end! < lastDay ? ' Work between the two is covered by neither, so it cannot be billable.' : '' }}</template>
      <template v-else>{{ replaces.name }} ends on {{ longDate(lastDay) }}, and its projects move to this one. Time worked up to then still counts in it. {{ settling }}{{ replaces.asked ? ' If that cuts short the period the client was asked about, the request for extra hours is withdrawn.' : '' }}</template>
      <template v-if="!prepaid && inherited">{{ ` Months before ${inherited} were invoiced elsewhere, and are not invoiced under this one either.` }}</template>
    </p>
    <p class="text-xs text-muted-foreground">
      <template v-if="prepaid">{{ parseMoney(form.price) === 0 ? '' : 'This drafts the invoice for the first hours. ' }}You can top up at any time.</template>
      <template v-else>You can change the fee, hours and rate later. The type{{ form.kind === 'averaged' ? ', averaging period' : '' }} and what happens to extra or unused hours stay fixed.</template>
    </p>
    <ErrorNote :message="error" />
    <DialogFooter>
      <Button type="button" variant="outline" @click="emit('cancel')">Cancel</Button>
      <Button :disabled="busy">{{ replaces ? 'Start this agreement' : 'Add agreement' }}</Button>
    </DialogFooter>
  </form>
</template>
