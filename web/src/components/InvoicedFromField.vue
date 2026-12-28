<script setup lang="ts">
import { computed, watch } from 'vue'
import { longMonth, monthRange, today } from '../format'
import AppSelect from './AppSelect.vue'
import FormField from './FormField.vue'

// For an agreement that was running before it was added here: the first month
// that is invoiced here. Null is the month it starts.
const props = defineProps<{ start: string; end?: string | null; counts: boolean }>()
const month = defineModel<string | null>({ required: true })

const options = computed(() => {
  const first = props.start.slice(0, 7)
  const next = monthRange(today(), 1)[0].slice(0, 7)
  const last = props.end && props.end.slice(0, 7) < next ? props.end.slice(0, 7) : next
  const out: { value: string | null; label: string }[] = [{ value: null, label: `${longMonth(first)}, when it started` }]
  for (let m = first; m < last; ) {
    m = monthRange(m + '-01', 1)[0].slice(0, 7)
    out.push({ value: m, label: longMonth(m) })
  }
  return out
})
// The dates may have moved past what was chosen.
watch(options, (list) => {
  if (!list.some((o) => o.value === month.value)) month.value = null
}, { immediate: true })
const hint = computed(() => {
  if (!month.value) return 'Choose a later month if the ones before it have been invoiced already.'
  return `The months before it are not invoiced here.${props.counts ? ' Their hours still count, so log or import them too.' : ''}`
})
</script>

<template>
  <FormField v-slot="{ id, hintId }" label="First month to invoice here" :hint="hint"><AppSelect :id="id" v-model="month" :aria-describedby="hintId" :options="options" /></FormField>
</template>
