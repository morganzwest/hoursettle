<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { exactly, extra, money, period } from '../format'
import type { PortalRequest } from '../types'

// Every request for extra hours that is no longer waiting, and what became of it.
const props = defineProps<{ requests: PortalRequest[]; tax?: string }>()
const most = 5
const all = ref(false)
const shown = computed(() => (all.value ? props.requests : props.requests.slice(0, most)))
const list = ref<HTMLElement>()
async function showAll() {
  all.value = true
  await nextTick()
  ;(list.value?.children[most] as HTMLElement | undefined)?.focus() // the button has gone
}
const answer = (r: PortalRequest) => {
  switch (r.status) {
    case 'agreed': return `Agreed by ${r.answeredBy}`
    case 'declined': return `Declined by ${r.answeredBy}`
    case 'withdrawn': return 'Withdrawn'
  }
  return 'Closed without an answer'
}
</script>

<template>
  <Card>
    <CardHeader><CardTitle>Extra hours</CardTitle><CardDescription>What you were asked for, and what you answered</CardDescription></CardHeader>
    <CardContent>
      <ul ref="list" class="divide-y">
        <li v-for="r in shown" :key="r.id" tabindex="-1" class="grid gap-x-8 outline-none gap-y-1 py-2.5 first:pt-0 last:pb-0 sm:grid-cols-2" :class="{ 'text-muted-foreground': r.status !== 'agreed' }">
          <div class="min-w-0">
            <p class="font-medium">{{ extra(r.minutes) }}, {{ period(r.first, r.last) }}</p>
            <p class="text-xs text-muted-foreground">{{ r.agreementName }}. {{ money(r.ratePence) }} an hour, at most {{ money(r.costPence) }}{{ tax ? `, plus ${tax}` : '' }}</p>
            <p class="text-xs wrap-anywhere whitespace-pre-line text-muted-foreground">{{ r.message }}</p>
          </div>
          <div class="min-w-0">
            <p>{{ answer(r) }}</p>
            <p class="text-xs text-muted-foreground">{{ exactly(r.endedAt!) }}</p>
            <p v-if="r.note" class="text-xs wrap-anywhere whitespace-pre-line text-muted-foreground">“{{ r.note }}”</p>
          </div>
        </li>
      </ul>
      <Button v-if="requests.length > most && !all" variant="ghost" class="w-full" @click="showAll">Show all {{ requests.length }}</Button>
    </CardContent>
  </Card>
</template>
