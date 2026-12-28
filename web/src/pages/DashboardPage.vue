<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useLoad } from '../api'
import AppSelect from '../components/AppSelect.vue'
import ClientTable from '../components/ClientTable.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import MonthChart from '../components/MonthChart.vue'
import PageHeader from '../components/PageHeader.vue'
import PersonAvatar from '../components/PersonAvatar.vue'
import StatTile from '../components/StatTile.vue'
import { monthName, roughMoney, short } from '../format'
import { can, teamKinds, user } from '../session'
import type { Dashboard, MonthEnd, Team } from '../types'

const route = useRoute()
const router = useRouter()

// Someone who runs billing starts with every client, and anyone else with their team.
const teamId = computed(() => Number(route.query.team) || (can('billing') ? 0 : user.value!.teams[0]!.id))
const { data: teams } = useLoad(() => api.get<Team[]>('/teams'))
const { data, error, reload } = useLoad(() => api.get<Dashboard>('/dashboard' + (teamId.value ? `?team=${teamId.value}` : '')))
const { data: monthEnd } = useLoad(async () => (can('billing') ? api.get<MonthEnd>('/month-end') : null))
watch(teamId, reload)

const choices = computed(() => [
  ...(can('billing') ? [{ value: 0, label: 'Every client' }] : []),
  ...(teams.value ?? []).map((t) => ({ value: t.id, label: t.name })),
])
const go = (id?: number) => router.push({ query: id ? { team: id } : {} })

const team = computed(() => data.value?.team ?? null)
const months = computed(() => data.value?.months ?? [])
const latest = computed(() => months.value.at(-1))
const toClose = computed(() => monthEnd.value?.items.filter((i) => !i.closed).length ?? 0)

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
  <PageHeader :title="team?.name ?? 'Dashboard'" :description="team ? `${teamKinds[team.kind]} team` : 'How every client is doing'">
    <AppSelect v-if="choices.length > 1" :model-value="teamId" :options="choices" class="w-52" aria-label="Whose clients" @update:model-value="go" />
  </PageHeader>
  <ErrorNote :message="error" />

  <div v-if="!data && !error" class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4"><Skeleton v-for="i in 4" :key="i" class="h-28 rounded-xl" /></div>
  <div v-else-if="data" class="space-y-4">
    <div class="grid grid-cols-2 gap-3 lg:grid-cols-4 lg:gap-4">
      <StatTile label="Clients" :value="data.clients.length" :note="mine.length ? `${mine.length} yours` : undefined" />
      <StatTile label="Need attention" :value="attention.length" :note="attention.length ? attention.slice(0, 2).map((c) => c.name).join(', ') + (attention.length > 2 ? ' and more' : '') : 'Nothing right now'" />
      <StatTile :label="`Hours in ${latest ? monthName(latest.month) : ''}`" :value="short(latest?.usedMinutes ?? 0)" :note="months.length > 1 ? `${short(months.at(-2)!.usedMinutes)} in ${monthName(months.at(-2)!.month)}` : undefined" />
      <StatTile v-if="data.monthlyValuePence !== undefined" label="Monthly fees" :value="roughMoney(data.monthlyValuePence)" note="From agreements in force" />
      <StatTile v-else-if="team" label="Without an owner" :value="unowned.length" :note="unowned.map((c) => c.name).join(', ') || 'Everyone has someone'" />
    </div>

    <Card v-if="toClose && !team" size="sm">
      <CardHeader class="items-center">
        <CardTitle>{{ toClose }} {{ toClose === 1 ? 'agreement is' : 'agreements are' }} waiting for {{ monthName(monthEnd!.month) }} to be closed</CardTitle>
        <CardDescription>Closing a month settles its hours and drafts the invoice.</CardDescription>
        <CardAction><Button size="sm" as-child><RouterLink to="/month-end">Go to month end</RouterLink></Button></CardAction>
      </CardHeader>
    </Card>

    <div class="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardHeader><CardTitle>Hours worked</CardTitle><CardDescription>Billable and not, by month</CardDescription></CardHeader>
        <CardContent><MonthChart label="Hours worked each month" :points="months.map((m) => ({ month: m.month, value: m.usedMinutes }))" :format="short" /></CardContent>
      </Card>
      <Card v-if="latest?.billedPence !== undefined">
        <CardHeader><CardTitle>Billed</CardTitle><CardDescription>Invoices by the month they were issued, before tax</CardDescription></CardHeader>
        <CardContent><MonthChart label="Billed each month" :points="months.map((m) => ({ month: m.month, value: m.billedPence! }))" :format="roughMoney" /></CardContent>
      </Card>
      <Card v-if="team" :class="{ 'lg:col-span-2': latest?.billedPence !== undefined }">
        <CardHeader><CardTitle>The team</CardTitle><CardDescription>Who looks after which clients</CardDescription></CardHeader>
        <CardContent>
          <ul class="grid gap-x-8 gap-y-3" :class="{ 'sm:grid-cols-2': latest?.billedPence !== undefined }">
            <li v-for="m in load" :key="m.userId" class="flex items-start gap-2.5">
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
    </div>

    <EmptyState v-if="!data.clients.length" title="No clients yet" :description="team ? 'Clients appear here once they are given to this team.' : 'Add a client, then a retainer or a project for them.'">
      <Button v-if="can('billing')" as-child><RouterLink to="/clients">Go to clients</RouterLink></Button>
    </EmptyState>
    <Card v-else>
      <CardHeader>
        <CardTitle class="self-center">Clients</CardTitle>
        <CardAction>
          <Tabs v-model="show">
            <TabsList>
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
  </div>
</template>
