<script setup lang="ts">
import { EllipsisIcon, PlusIcon } from '@lucide/vue'
import { ref } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { api, useLoad } from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import PersonAvatar from '../components/PersonAvatar.vue'
import TeamDialog from '../components/TeamDialog.vue'
import { can, teamKinds } from '../session'
import type { ClientCard, Team } from '../types'

const { data, error, reload } = useLoad(async () => {
  const [teams, clients] = await Promise.all([api.get<Team[]>('/teams'), api.get<ClientCard[]>('/clients')])
  return { teams, clients }
})
const clientsOf = (team: number, owner: number | null) =>
  data.value!.clients.filter((c) => c.active && c.teams.some((t) => t.teamId === team && t.ownerId === owner)).map((c) => c.name).join(', ')

const team = ref<Team>()
const editing = ref(false)
const deleting = ref(false)
function open(t?: Team) {
  team.value = t
  editing.value = true
}
function askToDelete(t: Team) {
  team.value = t
  deleting.value = true
}
const remove = async () => {
  await api.delete(`/teams/${team.value!.id}`)
  await reload()
}
</script>

<template>
  <PageHeader title="Teams" :description="can('billing') ? 'Sales and customer success teams, and the clients they look after' : 'Your teams, and the clients they look after'">
    <Button v-if="can('billing')" @click="open()"><PlusIcon />Create team</Button>
  </PageHeader>
  <ErrorNote :message="error" />
  <template v-if="data">
    <EmptyState v-if="!data.teams.length" title="No teams yet" description="People on a team see a dashboard of the clients it looks after. Create one for sales or customer success, then give it clients.">
      <Button @click="open()"><PlusIcon />Create team</Button>
    </EmptyState>
    <div class="grid gap-4 md:grid-cols-2">
      <Card v-for="t in data.teams" :key="t.id">
        <CardHeader>
          <CardTitle class="text-base">{{ t.name }}</CardTitle>
          <CardDescription>{{ teamKinds[t.kind] }}, {{ t.seesMoney ? 'sees hours and money' : 'sees hours only' }}</CardDescription>
          <CardAction v-if="can('billing')">
            <DropdownMenu>
              <DropdownMenuTrigger as-child><Button variant="ghost" size="icon-sm" :aria-label="`Actions for ${t.name}`"><EllipsisIcon /></Button></DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem @select="open(t)">Edit</DropdownMenuItem>
                <DropdownMenuItem variant="destructive" @select="askToDelete(t)">Delete</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </CardAction>
        </CardHeader>
        <CardContent class="flex-1">
          <ul class="space-y-3">
            <li v-for="m in t.members" :key="m.userId" class="flex items-start gap-2.5" :class="{ 'opacity-60': !m.active }">
              <PersonAvatar :name="m.name" />
              <div class="min-w-0">
                <p class="flex items-center gap-1.5 font-medium">{{ m.name }}<Badge v-if="m.lead" variant="secondary">Lead</Badge><Badge v-if="!m.active" variant="outline">Account off</Badge></p>
                <p class="text-xs text-muted-foreground">{{ clientsOf(t.id, m.userId) || 'No clients yet' }}</p>
              </div>
            </li>
            <li v-if="!t.members.length" class="text-muted-foreground">Nobody is on this team yet.</li>
            <li v-if="clientsOf(t.id, null)" class="border-t pt-3 text-xs text-muted-foreground">Without an owner: {{ clientsOf(t.id, null) }}</li>
          </ul>
        </CardContent>
        <CardFooter class="justify-between border-t py-2.5">
          <span class="text-muted-foreground">{{ t.clients }} {{ t.clients === 1 ? 'client' : 'clients' }}{{ t.synced ? ', people synced by SCIM' : '' }}</span>
          <Button variant="ghost" size="sm" as-child><RouterLink :to="`/dashboard?team=${t.id}`">Dashboard</RouterLink></Button>
        </CardFooter>
      </Card>
    </div>
  </template>
  <template v-if="can('billing')">
    <TeamDialog v-if="editing" v-model:open="editing" :team="team" @saved="reload" />
    <ConfirmDialog v-model:open="deleting" :title="`Delete ${team?.name}?`" description="Its people and clients stay. People who are on no other team stop seeing its clients." confirm="Delete team" destructive :action="remove" />
  </template>
</template>
