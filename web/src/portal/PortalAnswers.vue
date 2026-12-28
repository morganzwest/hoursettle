<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { exactly, money, period, short } from '../format'
import type { PortalRequest } from '../types'

// Every request for extra hours that is no longer waiting, and what became of it.
const props = defineProps<{ requests: PortalRequest[] }>()
const most = 5
const all = ref(false)
const shown = computed(() => (all.value ? props.requests : props.requests.slice(0, most)))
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
      <Table>
        <TableHeader><TableRow><TableHead class="pl-0">For</TableHead><TableHead class="text-right">Hours</TableHead><TableHead class="pr-0">Answer</TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="r in shown" :key="r.id" class="hover:bg-transparent" :class="{ 'text-muted-foreground': r.status !== 'agreed' }">
            <TableCell class="pl-0 align-top whitespace-normal">
              {{ period(r.first, r.last) }}
              <p class="text-xs text-muted-foreground">{{ r.agreementName }}</p>
              <p class="text-xs wrap-anywhere text-muted-foreground">{{ r.message }}</p>
            </TableCell>
            <TableCell class="text-right align-top">{{ short(r.minutes) }}</TableCell>
            <TableCell class="pr-0 align-top whitespace-normal">
              {{ answer(r) }}
              <p class="text-xs text-muted-foreground">{{ exactly(r.endedAt!) }}{{ r.status === 'agreed' ? `, at ${money(r.ratePence)} an hour` : '' }}</p>
              <p v-if="r.note" class="text-xs wrap-anywhere text-muted-foreground">“{{ r.note }}”</p>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <Button v-if="requests.length > most && !all" variant="ghost" class="w-full" @click="all = true">Show all {{ requests.length }}</Button>
    </CardContent>
  </Card>
</template>
