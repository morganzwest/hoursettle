<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, ApiError, useAction } from '../api'
import { addDays, longDate, moneyHint, parseMoney, parseTime, termsAfter, timeHint, today } from '../format'
import type { Agreement, OtherTerms } from '../types'
import AppDialog from './AppDialog.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import { fieldsOf, type Figures, figuresFrom, figuresGiven, need, replacing } from './terms'
import TextField from './TextField.vue'

// Changes the fee, hours or rate from a date on. It starts from the terms in
// force on that date, or from ones that were tried.
const props = defineProps<{ agreement: Agreement; firstOpen?: string; terms?: OtherTerms }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; stale: [] }>()

const has = computed(() => fieldsOf(props.agreement))
const from = ref('')
/** The figures that were typed or given, which stay when the date changes. */
const own = ref<Partial<Figures>>({})
const shown = computed(() => figuresFrom(props.agreement, from.value, own.value))
const field = (k: keyof Figures) => computed({ get: () => shown.value[k], set: (text) => (own.value = { ...own.value, [k]: text }) })
const [fee, hours, rate] = [field('fee'), field('hours'), field('rate')]
const replaces = computed(() => replacing(props.agreement, from.value, shown.value))
const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  const a = props.agreement
  const first = (props.firstOpen ?? today().slice(0, 7)) + '-01'
  from.value = first > a.start ? first : a.start
  own.value = props.terms ? figuresGiven(a, props.terms) : {}
  error.value = ''
}, { immediate: true })

/** New terms last until the next ones that are already set. */
const until = computed(() => {
  const next = termsAfter(props.agreement, from.value)
  return next && `These terms apply until ${longDate(addDays(next.from, -1))}. Other terms begin on ${longDate(next.from)}.`
})

const save = () =>
  run(async () => {
    const pounds = 'Enter money in pounds, like 1000 or 99.50.'
    const f = shown.value
    const terms = {
      from: from.value,
      monthlyFeePence: need(parseMoney(f.fee), pounds + moneyHint(f.fee)),
      allowanceMinutes: need(parseTime(f.hours), 'Enter hours like 10 or 7:30.' + timeHint(f.hours)),
      overageRatePence: need(parseMoney(f.rate), pounds + moneyHint(f.rate)),
    }
    try {
      await api.post(`/agreements/${props.agreement.id}/terms`, { ...terms, seen: props.agreement.terms })
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) emit('stale')
      throw e
    }
    open.value = false
    emit('saved')
  })
</script>

<template>
  <AppDialog v-model:open="open" title="Change terms" description="Months already closed keep their old terms. A change partway through a month is shared out by day.">
    <form class="space-y-4" @submit.prevent="save">
      <FormField v-slot="{ id, hintId }" label="From" :hint="until"><DatePicker :id="id" v-model="from" :aria-describedby="hintId" :min="agreement.start" :max="agreement.end ?? undefined" /></FormField>
      <TextField v-if="has.fee" v-model="fee" label="Monthly fee (£)" :hint="replaces.fee" inputmode="decimal" required />
      <TextField v-if="has.hours" v-model="hours" label="Hours a month" :hint="replaces.hours" required />
      <TextField v-if="has.rate" v-model="rate" label="Rate (£ an hour)" :hint="replaces.rate" inputmode="decimal" required />
      <ErrorNote :message="error" />
      <DialogFooter><Button :disabled="busy">Save new terms</Button></DialogFooter>
    </form>
  </AppDialog>
</template>
