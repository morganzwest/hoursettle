<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, ApiError, useAction } from '../api'
import { lastsUntil, longDate, moneyHint, parseMoney, parseTime, short, timeHint, today, words } from '../format'
import type { AgreementDetail } from '../types'
import AppDialog from './AppDialog.vue'
import AppSelect from './AppSelect.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import { lasting, need, poundsTyped } from './terms'
import TextField from './TextField.vue'

// Filled in from the last top-up, so the usual one is two clicks.
const props = defineProps<{ agreement: AgreementDetail }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; stale: [] }>()

const form = reactive({ hours: '', price: '', from: '', months: null as number | null })
const { busy, error, run } = useAction()
/** Somebody else topped it up while this was open. */
const beaten = ref(false)
watch(open, (now) => {
  if (!now) return
  const a = props.agreement
  const newest = a.prepaid!.blocks.find((b) => b.id === a.prepaid!.latest)
  const last = newest?.invoice?.status === 'void' ? newest : a.prepaid!.blocks.find((b) => b.invoice?.status !== 'void')
  const day = a.start > today() ? a.start : today()
  Object.assign(form, {
    hours: last ? short(last.minutes) : '',
    price: last ? poundsTyped(last.pricePence) : '',
    // One whose invoice was voided is put right from the same date.
    from: newest?.invoice?.status === 'void' ? newest.from : a.end && a.end < day ? a.end : day,
    months: last?.months ?? null,
  })
  error.value = ''
  beaten.value = false
}, { immediate: true })

/** Whether they end before anybody can use them from now on. */
const gone = computed(() => {
  const ends = [form.months && lastsUntil(form.from, form.months), props.agreement.end].filter((d) => !!d).sort()[0]
  return !!ends && ends < today()
})
/** They never last beyond the agreement. */
const hint = computed(() => {
  const chosen = form.months && lastsUntil(form.from, form.months)
  const end = props.agreement.end
  if (end && (!chosen || end < chosen)) return `Until ${longDate(end)}, when the agreement ends.`
  return chosen ? `Until ${longDate(chosen)}.` : undefined
})
const free = computed(() => parseMoney(form.price) === 0)
const left = computed(() => (props.agreement.balance?.allowedMinutes ?? 0) - (props.agreement.balance?.usedMinutes ?? 0))
const over = computed(() => Math.max(0, -left.value))
const save = () =>
  run(async () => {
    const minutes = need(parseTime(form.hours), 'Enter the hours bought, like 50.' + timeHint(form.hours))
    const pricePence = need(parseMoney(form.price), 'Enter the price in pounds, like 4250, or 0 for no invoice.' + moneyHint(form.price))
    try {
      await api.post(`/agreements/${props.agreement.id}/top-ups`, { minutes, pricePence, from: form.from, months: form.months, latest: props.agreement.prepaid!.latest })
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        beaten.value = true
        emit('stale')
      }
      throw e
    }
    toast.success(`${words(minutes)} added${pricePence ? ', and the invoice is drafted' : ''}`)
    open.value = false
    emit('saved')
  })
</script>

<template>
  <AppDialog v-model:open="open" :title="`Top up ${agreement.name}`">
    <form class="space-y-4" @submit.prevent="save">
      <div class="grid items-start gap-4 sm:grid-cols-2">
        <TextField v-model="form.hours" label="Hours" required />
        <TextField v-model="form.price" label="Price (£)" hint="Before tax. 0 drafts no invoice." inputmode="decimal" required />
        <FormField v-slot="{ id }" label="From"><DatePicker :id="id" v-model="form.from" :min="agreement.start" :max="agreement.end ?? undefined" /></FormField>
        <FormField v-slot="{ id, hintId }" label="Use within" :hint="hint"><AppSelect :id="id" v-model="form.months" :aria-describedby="hintId" :options="lasting" /></FormField>
      </div>
      <p v-if="gone" class="text-over-text">These hours end before today, so they only cover work that was done by then.</p>
      <p v-if="over" class="text-muted-foreground">{{ words(over) }} over {{ over === 60 || over < 2 ? 'comes' : 'come' }} out of these first.</p>
      <ErrorNote :message="error" />
      <p v-if="beaten && left > 0" class="text-muted-foreground">{{ words(left) }} {{ left === 60 ? 'is' : 'are' }} left now.</p>
      <DialogFooter><Button :aria-disabled="busy">{{ free ? 'Top up' : 'Top up and draft invoice' }}</Button></DialogFooter>
    </form>
  </AppDialog>
</template>
