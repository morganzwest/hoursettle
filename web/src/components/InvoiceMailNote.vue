<script setup lang="ts">
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import { dayMonth, listed, moment, sendings, weekday } from '../format'
import type { Invoice, InvoiceEmails, SentEmail } from '../types'
import ErrorNote from './ErrorNote.vue'

// Above an invoice: what was emailed, and which reminder comes next.
const props = defineProps<{ invoice: Invoice; emails: InvoiceEmails }>()
const emit = defineEmits<{ again: []; changed: [] }>()

const sent = computed(() => sendings(props.emails.history))
const reached = computed(() => sent.value.filter((s) => s.kind === 'invoice' && s.sent.length))
const reminded = computed(() => sent.value.filter((s) => s.kind === 'reminder' && s.sent.length).map((s) => moment(s.sent[0]!.sentAt!)).reverse())
const waiting = computed(() => sent.value.filter((s) => s.waiting.length))
/** Only the latest sending can still need something done. */
const failed = computed(() => (sent.value[0]?.failed.length ? sent.value[0] : undefined))
const to = (list: SentEmail[]) => listed(list.map((e) => e.to))
const held = (list: SentEmail[]) => {
  const e = list.find((e) => e.problem && e.nextAt)
  return e ? ` ${e.problem} The next try is ${moment(e.nextAt!)}.` : ''
}

/** The portal's switch is in the same box. */
const portal = computed(() => props.invoice.status !== 'void' && (props.invoice.portalOn || !props.invoice.inPortal))

const { busy, error, run } = useAction()
const reminder = computed(() => props.emails.reminder)
const client = computed(() => props.invoice.buyerName)
const next = computed(() => {
  const r = reminder.value
  switch (r?.state) {
    case 'next': return `Next reminder on ${weekday(r.on!)} ${dayMonth(r.on!)}, to ${listed(r.to!)}.`
    case 'nowhere': return `No reminders, because ${client.value} has no email address. Edit the client to add one.`
    case 'paused': return `Reminders are paused for ${client.value}. Edit the client to start them.`
    case 'stopped': return 'Reminders are stopped for this invoice.'
  }
  return ''
})
const stopped = computed(() => reminder.value?.state === 'stopped')
const toggle = () => run(async () => { await api.put(`/invoices/${props.invoice.id}/reminders`, { on: stopped.value }); emit('changed') })
</script>

<template>
  <div v-if="reached.length || reminded.length || waiting.length || failed || next || portal" class="mx-auto mb-3 max-w-3xl space-y-1.5 rounded-lg border bg-muted/50 px-3 py-2 text-sm print:hidden">
    <p v-for="s in waiting" :key="s.at" role="status">{{ s.kind === 'reminder' ? 'A reminder is on its way' : 'On its way' }} to <span class="font-medium break-words">{{ to(s.waiting) }}</span>.{{ held(s.waiting) }}</p>
    <div v-if="failed" class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-destructive">{{ failed.kind === 'reminder' ? 'The reminder did not reach' : 'Not emailed to' }} {{ to(failed.failed) }}. {{ failed.failed[0]!.problem }}</p>
      <Button v-if="emails.on" variant="outline" size="sm" @click="emit('again')">Email again</Button>
    </div>
    <p v-for="s in reached.slice(0, 3)" :key="s.at">Emailed to <span class="font-medium break-words">{{ to(s.sent) }}</span>, {{ moment(s.sent[0]!.sentAt!) }}.</p>
    <p v-if="reminded.length" class="text-muted-foreground">Reminder sent {{ listed(reminded) }}.</p>
    <div v-if="next" class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-muted-foreground">{{ next }}</p>
      <Button v-if="stopped || reminder?.state === 'next'" variant="outline" size="sm" :aria-disabled="busy" @click="toggle">{{ stopped ? 'Start reminders' : 'Stop reminders' }}</Button>
    </div>
    <slot />
    <ErrorNote :message="error" />
  </div>
</template>
