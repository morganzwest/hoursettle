<script setup lang="ts">
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction } from '../api'
import { dayMonth, today, weekday } from '../format'
import type { ClientAlert } from '../types'

// Alerts about hours used that clients are about to be sent, in time to stop
// one. Named says which client each is for.
defineProps<{ alerts: ClientAlert[]; named?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const { busy, error, run } = useAction()
const day = (d: string) => (d === today() ? 'today' : `on ${weekday(d)} ${dayMonth(d)}`)
async function stop(a: ClientAlert) {
  if (await run(() => api.delete(`/alerts/${a.id}`))) toast.success(`${a.clientName} will not be emailed about this`)
  else toast.error(error.value)
  emit('changed')
  keepFocus()
}
</script>

<template>
  <ul class="space-y-2 text-sm">
    <li v-for="a in alerts" :key="a.id" class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 rounded-lg bg-muted/60 py-1.5 pr-1.5 pl-3">
      <p class="min-w-0 wrap-anywhere">
        <RouterLink v-if="named" :to="`/clients/${a.clientId}`" class="font-medium hover:underline">{{ a.clientName }}</RouterLink>{{ named ? ': ' : '' }}{{ a.to }} will be told {{ day(a.on) }} that {{ a.threshold }}% of {{ a.agreementName }} is used.
      </p>
      <Button v-if="a.canStop" variant="outline" size="sm" :disabled="busy" :aria-label="`Do not tell ${a.clientName} that ${a.threshold}% of ${a.agreementName} is used`" @click="stop(a)">Do not send</Button>
    </li>
  </ul>
</template>
