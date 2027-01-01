<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, useAction } from '../api'
import { hasAllowance, moneyHint, parseMoney, parseTime, short, termsOn, timeHint, today } from '../format'
import type { Agreement, OtherTerms } from '../types'
import AppDialog from './AppDialog.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import { need, poundsTyped } from './terms'
import TextField from './TextField.vue'

// Changes the fee, hours or rate from a date on.
const props = defineProps<{ agreement: Agreement; firstOpen?: string; terms?: OtherTerms }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()

const measured = computed(() => hasAllowance(props.agreement))
const form = reactive({ from: '', fee: '', hours: '', rate: '' })
const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  const a = props.agreement
  const terms = props.terms ?? termsOn(a, today())
  const first = (props.firstOpen ?? today().slice(0, 7)) + '-01'
  Object.assign(form, {
    from: first > a.start ? first : a.start, fee: poundsTyped(terms.monthlyFeePence), hours: short(terms.allowanceMinutes), rate: poundsTyped(terms.overageRatePence),
  })
  error.value = ''
}, { immediate: true })

const save = () =>
  run(async () => {
    const pounds = 'Enter money in pounds, like 1000 or 99.50.'
    await api.post(`/agreements/${props.agreement.id}/terms`, {
      from: form.from,
      monthlyFeePence: need(parseMoney(form.fee), pounds + moneyHint(form.fee)),
      allowanceMinutes: need(parseTime(form.hours), 'Enter hours like 10 or 7:30.' + timeHint(form.hours)),
      overageRatePence: need(parseMoney(form.rate), pounds + moneyHint(form.rate)),
    })
    open.value = false
    emit('saved')
  })
</script>

<template>
  <AppDialog v-model:open="open" title="Change terms" description="Months already closed keep their old terms. A change partway through a month is shared out by day.">
    <form class="space-y-4" @submit.prevent="save">
      <FormField v-slot="{ id }" label="From"><DatePicker :id="id" v-model="form.from" :min="agreement.start" :max="agreement.end ?? undefined" /></FormField>
      <TextField v-if="agreement.kind !== 'payg'" v-model="form.fee" label="Monthly fee (£)" inputmode="decimal" required />
      <TextField v-if="measured" v-model="form.hours" label="Hours a month" required />
      <TextField v-if="agreement.kind === 'payg' || (measured && agreement.billOverage)" v-model="form.rate" label="Rate (£ an hour)" inputmode="decimal" required />
      <ErrorNote :message="error" />
      <DialogFooter><Button :disabled="busy">Save new terms</Button></DialogFooter>
    </form>
  </AppDialog>
</template>
