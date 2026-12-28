<script setup lang="ts">
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { api, useLoad } from '../api'
import { extra, listed, moment, noAnswer } from '../format'
import type { ClientRequest } from '../types'

// On the dashboard: clients who have not answered yet, or have just done so.
const { data: requests } = useLoad(() => api.get<ClientRequest[]>('/extra'))
const status = (r: ClientRequest) =>
  r.status === 'waiting' ? `Waiting since ${moment(r.askedAt)}` : `${r.status === 'agreed' ? 'Agreed' : 'Declined'} by ${r.answeredBy}, ${moment(r.endedAt!)}`
</script>

<template>
  <Card v-if="requests?.length">
    <CardHeader><CardTitle>Extra hours</CardTitle><CardDescription>Waiting for an answer, or answered this week</CardDescription></CardHeader>
    <CardContent>
      <ul class="space-y-2">
        <li v-for="r in requests" :key="r.id">
          <p class="flex justify-between gap-3"><RouterLink :to="`/agreements/${r.agreementId}`" class="min-w-0 truncate font-medium hover:underline">{{ r.clientName }}, {{ r.agreementName }}</RouterLink><span class="whitespace-nowrap">{{ extra(r.minutes) }}</span></p>
          <p class="text-xs text-muted-foreground" :class="{ 'text-over-text': r.status === 'declined' }">{{ status(r) }}</p>
          <p v-if="r.status === 'waiting' && r.blocked" class="text-xs text-over-text">{{ noAnswer(r.clientName, r.blocked) }}</p>
          <p v-if="r.unreached?.length" class="text-xs wrap-anywhere text-over-text">The email did not reach {{ listed(r.unreached) }}.</p>
        </li>
      </ul>
    </CardContent>
  </Card>
</template>
