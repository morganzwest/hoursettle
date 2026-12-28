<script setup lang="ts">
import { computed } from 'vue'
import { exactly, extra, listed, money, noAnswer } from '../format'
import type { ExtraRequest } from '../types'

// What became of a request for extra hours, as the company sees it.
const props = defineProps<{ request: ExtraRequest; client: string }>()
const said = computed((): [string, string] => {
  const r = props.request
  const hours = extra(r.minutes)
  const ended = r.endedAt ? exactly(r.endedAt) : ''
  switch (r.status) {
    case 'waiting': return [`Waiting for ${props.client} to answer:`, ` ${hours}, asked by ${r.askedBy} ${exactly(r.askedAt)}.`]
    case 'agreed': return [`${r.answeredBy} agreed to ${hours}`, `, ${ended}.`]
    case 'declined': return [`${r.answeredBy} declined ${hours}`, `, ${ended}.`]
    case 'withdrawn': return ['', `A request for ${hours} was withdrawn ${ended}.`]
    case 'closed': return ['', `${props.client} did not answer a request for ${hours} before the period was closed.`]
  }
})
</script>

<template>
  <div class="rounded-xl bg-muted/70 px-4 py-3 text-sm" :class="{ 'text-muted-foreground': request.status === 'withdrawn' || request.status === 'closed' }">
    <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-1">
      <div class="min-w-0 flex-1 basis-56">
        <p class="wrap-anywhere"><span class="font-medium">{{ said[0] }}</span>{{ said[1] }}</p>
        <p v-if="request.status === 'waiting'" class="whitespace-pre-line wrap-anywhere text-muted-foreground">“{{ request.message }}”</p>
        <p v-if="request.status === 'waiting' && request.blocked" class="mt-1 text-over-text">{{ noAnswer(client, request.blocked) }}</p>
        <p v-if="request.unreached?.length" class="mt-1 wrap-anywhere text-over-text">The email did not reach {{ listed(request.unreached) }}.</p>
        <p v-if="request.status !== 'waiting' && request.note" class="whitespace-pre-line wrap-anywhere text-muted-foreground">“{{ request.note }}”</p>
      </div>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
        <p class="text-muted-foreground">{{ money(request.ratePence) }} an hour, up to {{ money(request.costPence) }}</p>
        <slot />
      </div>
    </div>
    <p v-if="request.status !== 'waiting'" class="mt-1 text-xs wrap-anywhere text-muted-foreground">{{ request.answeredByEmail ? `Signed in as ${request.answeredByEmail}. ` : '' }}Asked by {{ request.askedBy }}: “{{ request.message }}”</p>
  </div>
</template>
