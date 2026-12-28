<script setup lang="ts">
import { PlusIcon, SearchIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useLoad } from '../api'
import AppSelect from '../components/AppSelect.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import ProjectDialog from '../components/ProjectDialog.vue'
import { can } from '../session'
import type { People, Project } from '../types'

const { data: projects, error, reload } = useLoad(() => api.get<Project[]>('/projects'))
const { data: users } = useLoad(async () => (can('billing') ? (await api.get<People>('/people')).users : []))
const names = (p: Project) => users.value?.filter((u) => p.memberIds.includes(u.id)).map((u) => u.name.split(' ')[0]).join(', ') || 'Nobody yet'

const search = ref('')
const show = ref<'open' | 'archived'>('open')
const listed = computed(() =>
  (projects.value ?? []).filter((p) => p.active === (show.value === 'open') && `${p.clientName} ${p.name}`.toLowerCase().includes(search.value.trim().toLowerCase())),
)

const project = ref<Project>()
const editing = ref(false)
function open(p?: Project) {
  project.value = p
  editing.value = true
}
</script>

<template>
  <PageHeader title="Projects">
    <Button v-if="can('billing')" @click="open()"><PlusIcon />Add project</Button>
  </PageHeader>
  <ErrorNote :message="error" />
  <PageLoading v-if="!projects && !error" />
  <EmptyState v-if="projects && !projects.length" title="No projects yet" :description="can('billing') ? 'Add a project so people have something to log time to.' : 'Ask a manager to add you to one.'">
    <Button v-if="can('billing')" @click="open()"><PlusIcon />Add project</Button>
  </EmptyState>
  <template v-else-if="projects">
    <div class="mb-3 flex flex-wrap gap-2">
      <InputGroup class="max-w-xs"><InputGroupInput v-model="search" type="search" placeholder="Search projects" aria-label="Search projects" /><InputGroupAddon><SearchIcon /></InputGroupAddon></InputGroup>
      <AppSelect v-if="projects.some((p) => !p.active)" v-model="show" :options="[{ value: 'open', label: 'Open' }, { value: 'archived', label: 'Archived' }]" class="w-32" aria-label="Which projects" />
    </div>
    <Card class="py-1">
      <CardContent>
        <Table v-if="listed.length">
          <TableHeader>
            <TableRow>
              <TableHead>Project</TableHead><TableHead>Client</TableHead><TableHead class="max-md:hidden">Billing</TableHead>
              <TableHead v-if="can('billing')" class="max-md:hidden">People</TableHead><TableHead v-if="can('billing')"><span class="sr-only">Actions</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="p in listed" :key="p.id">
              <TableCell class="font-medium whitespace-normal">{{ p.name }}</TableCell>
              <TableCell>
                <RouterLink v-if="p.clientId && can('billing')" :to="`/clients/${p.clientId}`" class="hover:underline">{{ p.clientName }}</RouterLink>
                <template v-else-if="p.clientName">{{ p.clientName }}</template>
                <Badge v-else variant="secondary">Internal</Badge>
              </TableCell>
              <TableCell class="text-muted-foreground max-md:hidden">{{ p.agreementName || 'Not billable' }}</TableCell>
              <TableCell v-if="can('billing')" class="max-w-56 truncate text-muted-foreground max-md:hidden">{{ names(p) }}</TableCell>
              <TableCell v-if="can('billing')" class="text-right"><Button variant="ghost" size="xs" :aria-label="`Edit ${p.name}`" @click="open(p)">Edit</Button></TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="py-6 text-center text-muted-foreground">No projects match.</p>
      </CardContent>
    </Card>
  </template>
  <ProjectDialog v-if="editing" v-model:open="editing" :project="project" @saved="reload" />
</template>
