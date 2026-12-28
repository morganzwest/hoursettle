<script setup lang="ts">
import { ref } from 'vue'
import { Button } from '@/components/ui/button'
import { api, keepFocus } from '../api'
import { dayMonth, today, weekday, words } from '../format'
import type { ClientAlert } from '../types'
import ConfirmDialog from './ConfirmDialog.vue'

// Alerts about hours used that clients are about to be sent, in time to stop
// one. Named says which client each is for.
const props = defineProps<{ alerts: ClientAlert[]; named?: boolean; onChanged: () => Promise<unknown> }>()
const day = (d: string) => (d === today() ? 'today' : `on ${weekday(d)} ${dayMonth(d)}`)
/** The same as the email's subject, which gives the hours as they are then. */
function about({ usedMinutes: used, allowedMinutes: allowed }: ClientAlert) {
  if (used > allowed) return `${words(used - allowed)} over`
  return used === allowed ? `all ${words(allowed)} used` : `${Math.floor((used / allowed) * 100)}% of hours used`
}
/** What they will still hear after this one is stopped. */
function next({ agreementName, usedMinutes: used, allowedMinutes: allowed }: ClientAlert) {
  if (used >= allowed) return 'Nothing else will be sent to them about these hours.'
  return `They still hear if ${agreementName} passes the next mark, at ${used * 100 >= allowed * 90 ? '' : '90% or '}100%.`
}
const picked = ref<ClientAlert>()
const stopping = ref(false)
function ask(a: ClientAlert) {
  picked.value = a
  stopping.value = true
}
async function stop() {
  await api.delete(`/alerts/${picked.value!.id}`)
  void props.onChanged().then(keepFocus) // the button has gone by then
}
</script>

<template>
  <ul class="space-y-2 text-sm">
    <li v-for="a in alerts" :key="a.id" class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 rounded-xl bg-muted/70 py-2.5 pr-2.5 pl-4">
      <p class="min-w-0 wrap-anywhere">
        <RouterLink v-if="named" :to="`/clients/${a.clientId}`" class="font-medium hover:underline">{{ a.clientName }}</RouterLink>{{ named ? ': ' : '' }}{{ a.to }} will be emailed {{ day(a.on) }}. {{ a.agreementName }}: {{ about(a) }}.
      </p>
      <Button v-if="a.canStop" variant="outline" size="sm" :aria-label="`Do not send ${a.clientName} the email about ${a.agreementName}`" @click="ask(a)">Do not send</Button>
    </li>
  </ul>
  <ConfirmDialog
    v-if="picked" v-model:open="stopping" title="Do not send this email?"
    :description="`${picked.clientName} will not be told about this. ${next(picked)}`" confirm="Do not send" :action="stop"
  />
</template>
