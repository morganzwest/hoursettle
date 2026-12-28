<script setup lang="ts">
import { computed, watch } from 'vue'
import { longMonth, monthRange, today } from '../format'
import AppSelect from './AppSelect.vue'
import FormField from './FormField.vue'

// For an agreement that was running before it was added here: the first month
// that is invoiced here. Null is the month it starts.
const props = defineProps<{ start: string; end?: string | null; counts: boolean }>()
const month = defineModel<string | null>({ required: true })

const after = (m: string) => monthRange(m + '-01', 1)[0].slice(0, 7)
/** The month after it ends, which stands for not invoicing any of it. */
const ended = computed(() => (props.end ? after(props.end.slice(0, 7)) : null))
const options = computed(() => {
  const first = props.start.slice(0, 7)
  const next = after(today().slice(0, 7))
  const last = ended.value && ended.value < next ? ended.value : next
  const out: { value: string | null; label: string }[] = [{ value: null, label: `${longMonth(first)}, when it started` }]
  for (let m = first; m < last; ) {
    m = after(m)
    out.push({ value: m, label: m === ended.value ? 'None, it was all invoiced already' : longMonth(m) })
  }
  return out
})
// The dates may have moved past what was chosen.
watch(options, (list) => {
  if (!list.some((o) => o.value === month.value)) month.value = month.value && ended.value && month.value > ended.value ? list.at(-1)!.value : null
}, { immediate: true })
const hint = computed(() => {
  if (!month.value) return 'Choose a later month if the ones before it have been invoiced already.'
  if (month.value === ended.value) return 'None of its months are invoiced here.'
  return `The months before it are not invoiced here.${props.counts ? ' Their hours still count, so log or import them too.' : ''}`
})
</script>

<template>
  <FormField v-slot="{ id, hintId }" label="First month to invoice here" :hint="hint"><AppSelect :id="id" v-model="month" :aria-describedby="hintId" :options="options" /></FormField>
</template>
