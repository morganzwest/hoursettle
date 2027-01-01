<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useChoice, useLoad } from '../api'
import AppSelect from '../components/AppSelect.vue'
import ClientAlerts from '../components/ClientAlerts.vue'
import ClientTable from '../components/ClientTable.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ExtraRequests from '../components/ExtraRequests.vue'
import MonthChart from '../components/MonthChart.vue'
import PageHeader from '../components/PageHeader.vue'
import PersonAvatar from '../components/PersonAvatar.vue'
import StatStrip from '../components/StatStrip.vue'
import StatTile from '../components/StatTile.vue'
import { monthName, roughMoney, short } from '../format'
import { can, teamKinds, user } from '../session'
import type { Dashboard, Team } from '../types'

const route = useRoute()
const router = useRouter()

// Someone who runs billing starts with every client, and anyone else with their team.
const teamId = computed(() => Number(route.query.team) || (can('billing') ? 0 : user.value!.teams[0]!.id))
const { data: teams } = useLoad(() => api.get<Team[]>('/teams'))
const { data, old, error, reload } = useChoice(() => teamId.value, (id) => api.get<Dashboard>('/dashboard' + (id ? `?team=${id}` : '')))

const choices = computed(() => [
  ...(can('billing') ? [{ value: 0, label: 'Every client' }] : []),
  ...(teams.value ?? []).map((t) => ({ value: t.id, label: t.name })),
])
const go = (id?: number) => router.push({ query: id ? { team: id } : {} })

/** The figures are for an earlier choice, and the ones asked for did not come. */
const failed = computed(() => old.value && !!error.value)
const team = computed(() => (failed.value ? null : (data.value?.team ?? null)))
const months = computed(() => data.value?.months ?? [])
const latest = computed(() => months.value.at(-1))

/** How many alerts to list before it is only a number. */
const most = 4
const show = ref<'all' | 'attention' | 'mine'>('all')
const isMine = (c: Dashboard['clients'][number]) => c.teams.some((t) => t.ownerId === user.value!.id && (!team.value || t.teamId === team.value.id))
const mine = computed(() => data.value?.clients.filter(isMine) ?? [])
const attention = computed(() => data.value?.clients.filter((c) => c.flags.length) ?? [])
const listed = computed(() => ({ all: data.value?.clients ?? [], attention: attention.value, mine: mine.value })[show.value])

/** Each person on the team, with the clients they look after. */
const load = computed(() =>
  (team.value?.members ?? [])
    .filter((m) => m.active)
    .map((m) => ({ ...m, clients: data.value!.clients.filter((c) => c.teams.some((t) => t.teamId === team.value!.id && t.ownerId === m.userId)) })),
)
const unowned = computed(() => data.value?.clients.filter((c) => c.teams.some((t) => t.teamId === team.value?.id && !t.ownerId)) ?? [])
</script>

<template>
  <PageHeader :title="team?.name ?? 'Dashboard'">
    <template v-if="team && teamKinds[team.kind].toLowerCase() !== team.name.toLowerCase()" #badges><Badge variant="secondary">{{ teamKinds[team.kind] }}</Badge></template>
    <AppSelect v-if="choices.length > 1" :model-value="teamId" :options="choices" class="w-44" aria-label="Whose clients" @update:model-value="go" />
  </PageHeader>
  <ErrorNote :message="error" />

  <Skeleton v-if="!data && !error" class="h-14 rounded-xl" />
  <div v-else-if="data && !failed" class="space-y-8 transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old">
    <StatStrip>
      <StatTile label="Clients" :value="data.clients.length" :note="mine.length ? `${mine.length} yours` : undefined" />
      <StatTile label="Need attention" :value="attention.length" :note="attention.slice(0, 2).map((c) => c.name).join(', ') + (attention.length > 2 ? ' and more' : '')" />
      <StatTile :label="`Hours in ${latest ? monthName(latest.month) : ''}`" :value="short(latest?.usedMinutes ?? 0)" :note="months.length > 1 ? `${short(months.at(-2)!.usedMinutes)} in ${monthName(months.at(-2)!.month)}` : undefined" />
      <StatTile v-if="data.monthlyValuePence !== undefined" label="Monthly fees" :value="roughMoney(data.monthlyValuePence)" note="agreements in force" />
      <StatTile v-else-if="team" label="Without an owner" :value="unowned.length" :note="unowned.map((c) => c.name).join(', ')" />
    </StatStrip>

    <div v-if="data.toClose" class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-xl bg-muted/70 py-2.5 pr-2.5 pl-4 text-sm">
      <p>{{ data.toClose }} {{ data.toClose === 1 ? 'agreement has' : 'agreements have' }} a finished month to close</p>
      <Button size="sm" as-child><RouterLink to="/month-end">Go to month end</RouterLink></Button>
    </div>

    <EmptyState v-if="!data.clients.length" title="No clients yet" :description="team ? 'Clients appear here once they are given to this team.' : 'Add a client, then an agreement or a project for them.'">
      <Button v-if="can('billing')" as-child><RouterLink to="/clients">Go to clients</RouterLink></Button>
    </EmptyState>
    <div v-else class="grid items-start gap-x-14 gap-y-10 wide:grid-cols-[minmax(0,1fr)_17rem]">
      <Card>
        <CardHeader>
          <CardTitle class="self-center">Clients</CardTitle>
          <CardAction>
            <Tabs v-model="show">
              <TabsList class="h-10!">
                <TabsTrigger value="all">All</TabsTrigger>
                <TabsTrigger value="attention">Need attention</TabsTrigger>
                <TabsTrigger v-if="mine.length" value="mine">Mine</TabsTrigger>
              </TabsList>
            </Tabs>
          </CardAction>
        </CardHeader>
        <CardContent>
          <ClientTable v-if="listed.length" :clients="listed" :team="team" @changed="reload" />
          <p v-else class="py-6 text-center text-muted-foreground">No clients need attention.</p>
        </CardContent>
      </Card>

      <div class="grid gap-x-14 gap-y-10 md:grid-cols-2 wide:grid-cols-1">
        <ExtraRequests v-if="can('billing')" class="md:max-wide:col-span-2" />
        <Card v-if="data.alerts.length" class="md:max-wide:col-span-2">
          <CardHeader><CardTitle>Emails about to go</CardTitle><CardDescription>To clients, about hours used</CardDescription></CardHeader>
          <CardContent>
            <ClientAlerts :alerts="data.alerts.slice(0, most)" named @changed="reload" />
            <p v-if="data.alerts.length > most" class="mt-2 text-xs text-muted-foreground">And {{ data.alerts.length - most }} more, on their clients' pages.</p>
          </CardContent>
        </Card>
        <Card v-if="team" class="md:max-wide:col-span-2">
          <CardHeader><CardTitle>Who looks after whom</CardTitle></CardHeader>
          <CardContent>
            <ul class="grid gap-3 md:max-wide:grid-cols-2">
              <li v-for="m in load" :key="m.userId" class="flex items-start gap-3">
                <PersonAvatar :name="m.name" />
                <div class="min-w-0">
                  <p class="flex items-center gap-1.5 font-medium">{{ m.name }}<Badge v-if="m.lead" variant="secondary">Lead</Badge></p>
                  <p class="text-xs text-muted-foreground">{{ m.clients.map((c) => c.name).join(', ') || 'No clients yet' }}</p>
                </div>
              </li>
              <li v-if="!load.length" class="text-muted-foreground">Nobody is on this team yet.</li>
            </ul>
          </CardContent>
        </Card>
        <Card>
          <CardHeader><CardTitle>Hours worked</CardTitle></CardHeader>
          <CardContent><MonthChart label="Hours worked each month" :points="months.map((m) => ({ month: m.month, value: m.usedMinutes }))" :format="short" /></CardContent>
        </Card>
        <Card v-if="latest?.billedPence !== undefined">
          <CardHeader><CardTitle>Billed</CardTitle><CardDescription>By the month issued, before tax</CardDescription></CardHeader>
          <CardContent><MonthChart label="Billed each month" :points="months.map((m) => ({ month: m.month, value: m.billedPence! }))" :format="roughMoney" /></CardContent>
        </Card>
      </div>
    </div>
  </div>
</template>
