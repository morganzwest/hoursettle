<script setup lang="ts">
import { computed, watch } from 'vue'
import AppSelect from './AppSelect.vue'
import FormField from './FormField.vue'
import TextField from './TextField.vue'
import { fieldsOf, type TermsForm } from './terms'

// The fields for one kind of monthly terms. Put them in a grid.
const form = defineModel<TermsForm>({ required: true })
const has = computed(() => fieldsOf(form.value))
const months = Array.from({ length: 11 }, (_, i) => ({ value: i + 2, label: `${i + 2} months` }))
const overage = [
  { value: true, label: 'Bill them' },
  { value: false, label: 'Record them, but do not bill' },
]
const unused = computed(() => [
  ...(form.value.kind === 'averaged' ? [{ value: 'expire' as const, label: 'Expire' }] : []),
  { value: 'carry' as const, label: 'Carry forward' },
  { value: 'cap' as const, label: 'Carry forward, up to a cap' },
])
// Rollover hours always carry, so expiring is not offered.
watch(() => form.value.kind, (kind) => {
  if (kind === 'rollover' && form.value.unused === 'expire') form.value.unused = 'carry'
}, { immediate: true })
</script>

<template>
  <TextField v-if="has.fee" v-model="form.fee" label="Monthly fee (£)" inputmode="decimal" required />
  <TextField v-if="has.hours" v-model="form.hours" label="Hours a month" required />
  <FormField v-if="form.kind === 'averaged'" v-slot="{ id }" label="Average over"><AppSelect :id="id" v-model="form.windowMonths" :options="months" /></FormField>
  <FormField v-if="has.hours" v-slot="{ id }" label="Hours over"><AppSelect :id="id" v-model="form.billOverage" :options="overage" /></FormField>
  <TextField v-if="has.rate" v-model="form.rate" :label="has.hours ? 'Rate for hours over (£ an hour)' : 'Rate (£ an hour)'" inputmode="decimal" required />
  <FormField v-if="has.carry" v-slot="{ id }" label="Unused hours"><AppSelect :id="id" v-model="form.unused" :options="unused" /></FormField>
  <TextField v-if="has.carry && form.unused === 'cap'" v-model="form.cap" label="Most hours to carry" required />
</template>
