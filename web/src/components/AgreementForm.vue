<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { FieldLegend, FieldSet } from '@/components/ui/field'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { api, useAction } from '../api'
import { parseMoney, parseTime, today } from '../format'
import type { Client, Kind } from '../types'
import AppSelect from './AppSelect.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import TextField from './TextField.vue'

const props = defineProps<{ client: Client }>()
const emit = defineEmits<{ saved: [id: number]; cancel: [] }>()

const kinds: { kind: Kind; name: string; about: string }[] = [
  { kind: 'averaged', name: 'Averaged hours', about: 'Busy and quiet months cancel out, and only the difference is billed.' },
  { kind: 'monthly', name: 'Monthly hours', about: 'A set number of hours. Each month stands alone.' },
  { kind: 'rollover', name: 'Rollover hours', about: 'Unused hours move into the next month.' },
  { kind: 'payg', name: 'Pay as you go', about: 'Every hour is billed.' },
  { kind: 'retainer', name: 'Fixed retainer', about: 'The same fee every month, however long it takes.' },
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
})
const months = Array.from({ length: 11 }, (_, i) => ({ value: i + 2, label: `${i + 2} months` }))
const overage = [
  { value: true, label: 'Bill them' },
  { value: false, label: 'Record them, but do not bill' },
]
const unused = computed(() => [
  ...(form.kind === 'averaged' ? [{ value: 'expire' as const, label: 'Expire' }] : []),
  { value: 'carry' as const, label: 'Carry forward' },
  { value: 'cap' as const, label: 'Carry forward, up to a cap' },
])
const has = computed(() => ({
  hours: ['averaged', 'monthly', 'rollover'].includes(form.kind),
  fee: form.kind !== 'payg',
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
      <TextField v-if="has.fee" v-model="form.fee" label="Monthly fee (£)" inputmode="decimal" required />
      <TextField v-if="has.hours" v-model="form.hours" label="Hours a month" required />
      <FormField v-if="form.kind === 'averaged'" v-slot="{ id }" label="Average over"><AppSelect :id="id" v-model="form.windowMonths" :options="months" /></FormField>
      <FormField v-if="has.hours" v-slot="{ id }" label="Hours over"><AppSelect :id="id" v-model="form.billOverage" :options="overage" /></FormField>
      <TextField v-if="needsRate" v-model="form.rate" :label="has.hours ? 'Rate for hours over (£ an hour)' : 'Rate (£ an hour)'" inputmode="decimal" required />
      <FormField v-if="has.carry" v-slot="{ id }" label="Unused hours"><AppSelect :id="id" v-model="form.unused" :options="unused" /></FormField>
      <TextField v-if="has.carry && form.unused === 'cap'" v-model="form.cap" label="Most hours to carry" required />
    </div>
    <p class="text-xs text-muted-foreground">
      You can change the fee, hours and rate later. The type{{ form.kind === 'averaged' ? ', averaging period' : '' }} and what happens to extra or unused hours stay fixed.
    </p>
    <ErrorNote :message="error" />
    <DialogFooter>
      <Button type="button" variant="outline" @click="emit('cancel')">Cancel</Button>
      <Button :disabled="busy">Add retainer</Button>
    </DialogFooter>
  </form>
</template>
