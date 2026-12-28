<script setup lang="ts">
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import { dayMonth, listed, moment, weekday } from '../format'
import type { Invoice, InvoiceEmails, SentEmail } from '../types'
import ErrorNote from './ErrorNote.vue'

// Above an invoice: what was emailed, and which reminder comes next.
const props = defineProps<{ invoice: Invoice; emails: InvoiceEmails }>()
const emit = defineEmits<{ again: []; changed: [] }>()

const real = computed(() => props.emails.history.filter((e) => !e.copy))
/** The latest email to each address, unless it went well and an older line says so. */
const lines = computed(() => {
  const seen = new Set<string>()
  const latest = real.value.filter((e) => e.kind === 'invoice' && !seen.has(e.to) && seen.add(e.to))
  const group = (status: SentEmail['status']) => latest.filter((e) => e.status === status)
  return { sent: group('sent'), waiting: group('waiting'), failed: group('failed') }
})
const held = computed(() => lines.value.waiting.find((e) => e.problem && e.nextAt))
const reminded = computed(() => real.value.filter((e) => e.kind === 'reminder' && e.status === 'sent').map((e) => e.sentAt!))
const failedReminder = computed(() => (real.value[0]?.kind === 'reminder' && real.value[0].status === 'failed' ? real.value[0] : undefined))
const to = (list: SentEmail[]) => listed(list.map((e) => e.to).toReversed())

const { busy, error, run } = useAction()
const remind = (on: boolean) => run(async () => { await api.put(`/invoices/${props.invoice.id}/reminders`, { on }); emit('changed') })
const reminder = computed(() => props.emails.reminder)
const shown = computed(() => real.value.length > 0 || (reminder.value && reminder.value.state !== 'done'))
</script>

<template>
  <div v-if="shown" class="mx-auto mb-3 max-w-3xl space-y-1.5 rounded-lg bg-muted px-3 py-2 text-sm print:hidden">
    <p v-if="lines.sent.length">Emailed to <span class="font-medium break-words">{{ to(lines.sent) }}</span>, {{ moment(lines.sent[0]!.sentAt!) }}.</p>
    <p v-if="lines.waiting.length" class="text-muted-foreground">On its way to {{ to(lines.waiting) }}.<template v-if="held"> {{ held.problem }} The next try is {{ moment(held.nextAt!) }}.</template></p>
    <div v-if="lines.failed.length || failedReminder" class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-destructive">
        <template v-if="lines.failed.length">Not emailed to {{ to(lines.failed) }}. {{ lines.failed[0]!.problem }}</template>
        <template v-else>The last reminder did not reach {{ failedReminder!.to }}. {{ failedReminder!.problem }}</template>
      </p>
      <Button v-if="emails.on" variant="outline" size="sm" @click="emit('again')">Email again</Button>
    </div>
    <p v-if="reminded.length" class="text-muted-foreground">Reminder sent {{ listed(reminded.toReversed().map((at) => moment(at))) }}.</p>
    <div v-if="reminder && reminder.state !== 'done'" class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-muted-foreground">
        <template v-if="reminder.state === 'next'">Next reminder on {{ weekday(reminder.on!) }} {{ dayMonth(reminder.on!) }}, to {{ listed(reminder.to!) }}.</template>
        <template v-else-if="reminder.state === 'nowhere'">No reminders, because {{ invoice.buyerName }} has no email address. Edit the client to add one.</template>
        <template v-else-if="reminder.state === 'paused'">Reminders are paused for {{ invoice.buyerName }}. Edit the client to start them.</template>
        <template v-else>Reminders are stopped for this invoice.</template>
      </p>
      <Button v-if="reminder.state === 'next'" variant="outline" size="sm" :disabled="busy" @click="remind(false)">Stop reminders</Button>
      <Button v-else-if="reminder.state === 'stopped'" variant="outline" size="sm" :disabled="busy" @click="remind(true)">Start reminders</Button>
    </div>
    <ErrorNote :message="error" />
  </div>
</template>
