<script setup lang="ts">
import { computed } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import { eventNames } from '../connections'
import { moment } from '../format'
import type { Webhook, WebhookMessage } from '../types'
import ErrorNote from './ErrorNote.vue'

// What one address was told. The buttons that change it go beside "Send a test".
const props = defineProps<{ hook: Webhook }>()
const emit = defineEmits<{ tried: [] }>()

interface Page { messages: WebhookMessage[]; more: boolean }
const path = `/webhooks/${props.hook.id}`
/** How many times somebody has asked for earlier ones, and one more. */
let pages = 1
const loading = useLoad(async () => {
  const all: Page = { messages: [], more: true }
  for (let i = 0; i < pages && all.more; i++) {
    const last = all.messages.at(-1)
    const page = await api.get<Page>(`${path}/messages${last ? `?before=${last.id}` : ''}`)
    all.messages.push(...page.messages)
    all.more = page.more
  }
  emit('tried')
  return all
})
const { data, error: loadError, reload } = loading
const again = useWatching(loading, (p) => p.messages.some((m) => m.status === 'waiting' && !m.problem))
const messages = computed(() => data.value?.messages ?? [])

const { busy, error, run } = useAction()
const send = async (m?: WebhookMessage) => {
  again()
  if (await run(() => api.post(m ? `${path}/messages/${m.id}` : path + '/test'))) toast.success(m ? 'On its way again' : 'Test on its way')
  await reload()
  keepFocus()
}
const showMore = () =>
  run(async () => {
    pages++
    await reload()
    keepFocus()
  })
/** One that is about to be tried anyway needs no button. */
const soon = (m: WebhookMessage) => m.status === 'waiting' && (!m.problem || !m.nextAt || new Date(m.nextAt).getTime() < Date.now() + 2 * 60_000)

const states: Record<WebhookMessage['status'], string> = { waiting: 'Waiting', accepted: 'Accepted', failed: 'Failed', cancelled: 'Dropped' }
const answer = (m: WebhookMessage) => {
  const tried = m.attempts > 1 ? ` Tried ${m.attempts} times.` : ''
  const next = m.status === 'waiting' && m.problem && m.nextAt ? ` The next try is ${moment(m.nextAt)}.` : ''
  return (m.status === 'accepted' ? `Answered ${m.answer}.` : m.problem) + tried + next
}
const capital = (s: string) => s[0]!.toUpperCase() + s.slice(1)
</script>

<template>
  <div class="mb-3 flex flex-wrap gap-2">
    <Button size="sm" :disabled="!hook.enabled" :aria-disabled="busy" @click="send()">Send a test</Button>
    <slot />
  </div>
  <ErrorNote :message="loadError || error" class="mb-3" />
  <Table v-if="messages.length">
    <TableHeader><TableRow><TableHead>What</TableHead><TableHead class="max-md:hidden">When</TableHead><TableHead>Answer</TableHead><TableHead><span class="sr-only">Send again</span></TableHead></TableRow></TableHeader>
    <TableBody>
      <TableRow v-for="m in messages" :key="m.id">
        <TableCell class="align-top whitespace-normal"><span class="font-medium">{{ eventNames[m.event] ?? m.event }}</span><p class="text-xs text-muted-foreground md:hidden">{{ capital(moment(m.at)) }}</p></TableCell>
        <TableCell class="align-top text-muted-foreground max-md:hidden">{{ capital(moment(m.at)) }}</TableCell>
        <TableCell class="align-top whitespace-normal"><Badge :variant="m.status === 'failed' ? 'destructive' : m.status === 'accepted' ? 'secondary' : 'outline'">{{ states[m.status] }}</Badge><p class="mt-0.5 text-xs wrap-anywhere text-muted-foreground">{{ answer(m) }}</p></TableCell>
        <TableCell class="text-right align-top"><Button v-if="hook.enabled && !soon(m)" variant="outline" size="sm" :aria-disabled="busy" :aria-label="`${m.status === 'waiting' ? 'Try now' : 'Send again'}: ${eventNames[m.event] ?? m.event}, ${moment(m.at)}`" @click="send(m)">{{ m.status === 'waiting' ? 'Try now' : 'Send again' }}</Button></TableCell>
      </TableRow>
    </TableBody>
  </Table>
  <p v-else-if="data" class="text-muted-foreground">Nothing yet.</p>
  <Button v-if="data?.more" variant="ghost" class="w-full" :aria-disabled="busy" @click="showMore">Show earlier</Button>
</template>
