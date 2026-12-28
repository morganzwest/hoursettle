<script setup lang="ts">
import { computed, reactive } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { FieldLegend, FieldSet } from '@/components/ui/field'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { api, useAction } from '../api'
import { addDays, longDate, parseMoney, parseTime, today, words } from '../format'
import type { Balance, OtherTerms } from '../types'
import AppSelect from './AppSelect.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import { kinds, lasting, need, readTerms, typed, type TermsForm } from './terms'
import TermsFields from './TermsFields.vue'
import TextField from './TextField.vue'

const props = defineProps<{
  client: { id: number }
  /** Terms to begin with. */
  terms?: OtherTerms
  /** The agreement this one takes over from, and the first day it can. */
  replaces?: { id: number; name: string; from: string; balance?: Balance | null }
}>()
const emit = defineEmits<{ saved: [id: number]; cancel: [] }>()

const form = reactive<TermsForm & { name: string; start: string; end: string; price: string; months: number | null }>({
  kind: 'averaged', hours: '10', fee: '', rate: '', windowMonths: 3, billOverage: true, unused: 'expire', cap: '5',
  ...(props.terms && typed(props.terms)),
  name: props.replaces?.name ?? '',
  start: props.replaces?.from ?? today().slice(0, 8) + '01',
  end: '',
  price: '',
  months: null,
})
const prepaid = computed(() => form.kind === 'prepaid')
const { busy, error, run } = useAction()
/** What ending the old agreement does to its hours. */
const settling = computed(() => {
  const b = props.replaces?.balance
  if (!b) return ''
  const left = b.allowedMinutes - b.usedMinutes
  const now = left > 0 ? `${words(left)} ${left === 60 ? 'is' : 'are'} left now.` : left < 0 ? `It is ${words(-left)} over now.` : ''
  return `It settles on that day, and hours still unused then expire. ${now}`
})

const submit = () =>
  run(async () => {
    const common = { clientId: props.client.id, name: form.name, kind: form.kind, start: form.start, end: form.end || null, replaces: props.replaces?.id ?? null }
    let body: object
    if (prepaid.value) {
      const minutes = need(parseTime(form.hours), 'Enter the hours bought, like 50.')
      const pricePence = need(parseMoney(form.price), 'Enter the price in pounds, like 4250, or 0 for no invoice.')
      body = { ...common, block: { minutes, pricePence, from: form.start, months: form.months } }
    } else {
      const { kind: _, monthlyFeePence, allowanceMinutes, overageRatePence, ...rest } = readTerms(form)
      body = { ...common, ...rest, terms: { from: form.start, monthlyFeePence, allowanceMinutes, overageRatePence } }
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
        <FormField v-slot="{ id }" label="Use within"><AppSelect :id="id" v-model="form.months" :options="lasting" /></FormField>
      </template>
      <TermsFields v-else v-model="form" />
    </div>
    <p v-if="replaces" class="rounded-lg bg-muted/60 px-3 py-2">{{ replaces.name }} ends on {{ longDate(addDays(form.start, -1)) }}, and its projects move to this one. Time worked up to then still counts in it. {{ settling }}</p>
    <p class="text-xs text-muted-foreground">
      <template v-if="prepaid">{{ parseMoney(form.price) === 0 ? '' : 'This drafts the invoice for the first hours. ' }}You can top up at any time.</template>
      <template v-else>You can change the fee, hours and rate later. The type{{ form.kind === 'averaged' ? ', averaging period' : '' }} and what happens to extra or unused hours stay fixed.</template>
    </p>
    <ErrorNote :message="error" />
    <DialogFooter>
      <Button type="button" variant="outline" @click="emit('cancel')">Cancel</Button>
      <Button :disabled="busy">{{ replaces ? 'Start this agreement' : 'Add retainer' }}</Button>
    </DialogFooter>
  </form>
</template>
