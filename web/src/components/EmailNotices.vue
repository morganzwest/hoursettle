<script setup lang="ts">
import { ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, useAction, useLoad } from '../api'
import { dayMonth, invoiceNumber, listed, mediumDate, today, weekday } from '../format'
import { can } from '../session'
import type { EmailStatus } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'

// On the list of invoices: email that is not getting through, and reminders
// that are about to go, in case somebody has already paid.
const emit = defineEmits<{ changed: []; failed: [ids: number[]] }>()
const { data: status, reload } = useLoad(async () => {
  const s = await api.get<EmailStatus>('/email-status')
  emit('failed', s.failed)
  return s
})
const open = ref(false)
const { busy, error, run } = useAction()
const settle = (id: number, paid: boolean) =>
  run(async () => {
    if (paid) await api.put(`/invoices/${id}/status`, { status: 'paid' })
    else await api.put(`/invoices/${id}/reminders`, { on: false })
    toast.success(paid ? 'Marked as paid' : 'Reminders stopped for this invoice')
    await reload()
    if (!status.value?.next.length) open.value = false
    if (paid) emit('changed')
  })
const day = (d: string) => (d === today() ? 'today' : `on ${weekday(d)} ${dayMonth(d)}`)
</script>

<template>
  <div v-if="status?.on" class="mb-3 space-y-2 text-sm empty:hidden">
    <div v-if="status.problem" class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-destructive/10 px-3 py-2">
      <p class="text-destructive">Email is not getting through. {{ status.problem }} {{ can('admin') ? '' : 'Tell an admin.' }}</p>
      <Button v-if="can('admin')" variant="outline" size="sm" as-child><RouterLink to="/email">Email settings</RouterLink></Button>
    </div>
    <div v-if="status.next.length" class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted px-3 py-2">
      <p>{{ status.next.length === 1 ? 'A reminder goes' : `${status.next.length} reminders go` }} out {{ day(status.nextOn!) }}. <span class="text-muted-foreground">Has anybody paid already?</span></p>
      <Button variant="outline" size="sm" @click="open = true">{{ status.next.length === 1 ? 'Check it' : 'Check them' }}</Button>
    </div>
  </div>
  <AppDialog v-if="status" v-model:open="open" title="Reminders about to go" description="Mark any that have been paid, so that nobody is chased by mistake." wide>
    <ul class="divide-y">
      <li v-for="r in status.next" :key="r.invoiceId" class="flex flex-wrap items-center justify-between gap-2 py-2">
        <div class="min-w-0">
          <p><RouterLink :to="`/invoices/${r.invoiceId}`" class="font-medium hover:underline">{{ invoiceNumber(r.number) }}</RouterLink>, {{ r.clientName }}</p>
          <p class="text-xs break-words text-muted-foreground">Was due {{ mediumDate(r.dueOn) }}. Goes to {{ listed(r.to) }}</p>
        </div>
        <div class="flex gap-2">
          <Button variant="outline" size="sm" :disabled="busy" :aria-label="`Stop reminders about ${invoiceNumber(r.number)}`" @click="settle(r.invoiceId, false)">Stop</Button>
          <Button size="sm" :disabled="busy" :aria-label="`Mark ${invoiceNumber(r.number)} as paid`" @click="settle(r.invoiceId, true)">Mark as paid</Button>
        </div>
      </li>
    </ul>
    <ErrorNote :message="error" />
  </AppDialog>
</template>
