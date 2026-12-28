<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction, useLoad } from '../api'
import { dayMonth, invoiceNumber, listed, mediumDate, money, today, weekday } from '../format'
import { failedToLoad, type Notice } from '../notices'
import { can } from '../session'
import type { EmailStatus } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'

// On the list of invoices: email that is not getting through, and reminders
// that are about to go, in case somebody has already paid.
const emit = defineEmits<{ changed: []; failed: [ids: number[]]; notices: [list: Notice[]] }>()
const { data: status, error: loadError, reload } = useLoad(async () => {
  const s = await api.get<EmailStatus>('/email-status')
  emit('failed', s.failed.map((f) => f.id))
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
    keepFocus()
    if (paid) emit('changed')
  })
const notices = computed(() => {
  if (!status.value) return [failedToLoad('email', 'Email', reload)]
  const { problem, failed, next, nextOn } = status.value
  const list: Notice[] = []
  if (problem) list.push({ key: 'email', rank: 2, bad: true, text: `Email is not getting through. ${problem}${can('admin') ? '' : ' Tell an admin.'}`, ...(can('admin') && { label: 'Email settings', to: '/email' }) })
  if (failed.length) list.push({ key: 'failed', rank: 4, bad: true, text: 'Not emailed to everybody:', links: failed })
  if (next.length) list.push({ key: 'reminders', rank: 6, text: `${next.length === 1 ? 'A reminder goes' : `${next.length} reminders go`} out ${day(nextOn!)}. Has anybody paid already?`, label: next.length === 1 ? 'Check it' : 'Check them', act: () => (open.value = true) })
  return list
})
watch([status, loadError], () => emit('notices', notices.value))
const day = (d: string) => (d === today() ? 'today' : `on ${weekday(d)} ${dayMonth(d)}`)
</script>

<template>
  <AppDialog v-if="status" v-model:open="open" title="Reminders about to go" description="Mark any that have been paid, so that nobody is chased by mistake." wide>
    <ul class="divide-y">
      <li v-for="r in status.next" :key="r.invoiceId" class="flex flex-wrap items-center justify-between gap-2 py-2">
        <div class="min-w-0">
          <p class="wrap-anywhere"><RouterLink :to="`/invoices/${r.invoiceId}`" class="font-medium hover:underline">{{ invoiceNumber(r.number) }}</RouterLink>, {{ r.clientName }}, {{ money(r.totalPence) }}</p>
          <p class="text-xs wrap-anywhere text-muted-foreground">Was due {{ mediumDate(r.dueOn) }}. Goes to {{ listed(r.to) }}</p>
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
