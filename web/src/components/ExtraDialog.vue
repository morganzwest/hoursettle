<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, useAction } from '../api'
import { extra, listed, money, parseTime, period, short, words } from '../format'
import { can } from '../session'
import type { ExtraQuote } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

// Asks a client to agree to extra hours in the period that begins in a month.
const props = defineProps<{ agreement: number; client: { id: number; name: string }; month: string }>()
const emit = defineEmits<{ asked: [] }>()
const open = defineModel<boolean>('open', { required: true })
const path = computed(() => `/agreements/${props.agreement}/extra`)

const quote = ref<ExtraQuote | null>(null)
const hours = ref('')
const message = ref('')
const email = ref(false)
const load = useAction()
const { busy, error, run } = useAction()
const refresh = () => load.run(async () => (quote.value = await api.get<ExtraQuote>(`${path.value}?month=${props.month}`)))
watch(open, async (on) => {
  if (!on) return
  quote.value = null
  hours.value = message.value = error.value = ''
  if (!(await refresh())) return
  const q = quote.value! as ExtraQuote
  const over = q.usedMinutes - q.includedMinutes - q.agreedMinutes
  if (over > 0) hours.value = short(over)
  email.value = q.email
})

const minutes = computed(() => parseTime(hours.value))
const cost = computed(() => Math.floor(((minutes.value ?? 0) * (quote.value?.ratePence ?? 0) + 30) / 60))
const intro = computed(() => {
  const q = quote.value
  if (!q || q.blocked) return undefined
  const before = q.agreedMinutes ? ` and the ${extra(q.agreedMinutes)} agreed already` : ''
  return `For ${period(q.first, q.last)}, after the ${words(q.includedMinutes)} included${before}. ${q.usedMinutes ? `${words(q.usedMinutes)} used so far.` : 'None are used yet.'}`
})
const blocked = computed(() => {
  const name = props.client.name
  switch (quote.value?.blocked) {
    case 'company': return `Clients answer in the client portal, which is off. ${can('admin') ? '' : 'An admin can turn it on.'}`
    case 'client': return `${name} answers in the client portal, which is off for them.`
    case 'nobody': return `Nobody at ${name} is invited to the portal yet, so there is nobody to answer.`
    case 'invited': return `Nobody at ${name} has accepted their invite to the portal yet, so there is nobody to answer.`
  }
  return ''
})
async function ask() {
  if (!minutes.value) {
    error.value = 'Enter hours like 8 or 7:30.'
    return
  }
  const asked = await run(() => api.post(path.value, { month: props.month, minutes: minutes.value, message: message.value, email: email.value, ratePence: quote.value!.ratePence }))
  if (asked) {
    open.value = false
    toast.success(`${props.client.name} can answer in the portal`)
    emit('asked')
  } else await refresh() // the price may have changed
}
</script>

<template>
  <AppDialog v-model:open="open" :title="`Ask ${client.name} for extra hours`" :description="intro">
    <ErrorNote :message="load.error.value" />
    <template v-if="quote?.blocked">
      <p class="text-sm text-muted-foreground">{{ blocked }}</p>
      <DialogFooter>
        <Button v-if="quote.blocked !== 'company'" as-child><RouterLink :to="`/clients/${client.id}?tab=portal`">{{ quote.blocked === 'nobody' ? 'Invite somebody' : 'Open portal settings' }}</RouterLink></Button>
        <Button v-else-if="can('admin')" as-child><RouterLink to="/client-portal">Set up the portal</RouterLink></Button>
      </DialogFooter>
    </template>
    <form v-else-if="quote" class="space-y-4" @submit.prevent="ask">
      <TextField v-model="hours" label="Extra hours" autocomplete="off" required />
      <TextField v-model="message" label="What they are for" multiline maxlength="1000" required />
      <SwitchField v-if="quote.email" v-model="email" label="Email it to them" :hint="`To ${listed(quote.to)}. They answer in the portal.`" />
      <p v-else class="text-sm text-muted-foreground">{{ listed(quote.to) }} can answer in the portal. Email is not set up, so tell them to look.</p>
      <p class="rounded-lg border bg-muted/50 px-3 py-2 text-sm">
        {{ minutes ? `${extra(minutes)} at ${money(quote.ratePence)} an hour is ${money(cost)}${quote.taxLabel ? `, before ${quote.taxLabel}` : ''}.` : `${money(quote.ratePence)} an hour${quote.taxLabel ? `, before ${quote.taxLabel}` : ''}.` }}
        <span class="text-muted-foreground">Only hours still over at the end are charged. {{ quote.showsUsed ? 'They also see the hours used so far.' : 'They do not see the hours used so far.' }}</span>
      </p>
      <ErrorNote :message="error" />
      <DialogFooter><Button :aria-disabled="busy">Ask {{ client.name }}</Button></DialogFooter>
    </form>
  </AppDialog>
</template>
