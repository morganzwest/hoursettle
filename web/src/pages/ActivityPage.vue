<script setup lang="ts">
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useAction } from '../api'
import AppSelect from '../components/AppSelect.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import type { Activity, Area } from '../types'

const areas: { value: Area | ''; label: string }[] = [
  { value: '', label: 'Everything' },
  { value: 'billing', label: 'Billing' },
  { value: 'clients', label: 'Clients and teams' },
  { value: 'time', label: "Others' time" },
  { value: 'people', label: 'People' },
  { value: 'access', label: 'Signing in' },
  { value: 'portal', label: 'Client portal' },
  { value: 'company', label: 'Company' },
]
const area = ref<Area | ''>('')
const events = ref<Activity['events']>()
const more = ref(false)
const { busy, error, run } = useAction()

async function load(before?: number) {
  const chosen = area.value
  const query = new URLSearchParams({ ...(chosen && { area: chosen }), ...(before && { before: String(before) }) })
  const page = await api.get<Activity>(`/activity?${query}`)
  if (chosen !== area.value) return
  events.value = before ? [...(events.value ?? []), ...page.events] : page.events
  more.value = page.more
}
void run(load)
watch(area, () => load().catch(() => run(load)))

const when = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' })
</script>

<template>
  <PageHeader title="Activity">
    <AppSelect v-model="area" :options="areas" class="w-44" aria-label="What to show" />
  </PageHeader>
  <ErrorNote :message="error" class="mb-3" />
  <EmptyState v-if="events && !events.length" title="Nothing yet" description="Changes are listed here, with who made them and when." />
  <Card v-else-if="events" class="gap-0 py-1">
    <CardContent>
      <Table>
        <TableHeader><TableRow><TableHead>When</TableHead><TableHead class="max-sm:hidden">Who</TableHead><TableHead>What</TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="e in events" :key="e.id">
            <TableCell class="w-0 align-top text-muted-foreground max-sm:text-xs">{{ when.format(new Date(e.at)) }}</TableCell>
            <TableCell class="w-0 pr-6 align-top font-medium max-sm:hidden">{{ e.actor }}</TableCell>
            <TableCell class="break-words whitespace-normal"><span class="font-medium sm:hidden">{{ e.actor }}: </span>{{ e.summary }}</TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <Button v-if="more" variant="ghost" class="w-full" :disabled="busy" @click="run(() => load(events!.at(-1)!.id))">Show earlier</Button>
    </CardContent>
  </Card>
</template>
