<script setup lang="ts">
import { PlusIcon, SearchIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { api, useLoad } from '../api'
import AppSelect from '../components/AppSelect.vue'
import ClientDialog from '../components/ClientDialog.vue'
import ClientTable from '../components/ClientTable.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import { can } from '../session'
import type { ClientCard } from '../types'

const router = useRouter()
const { data: clients, error } = useLoad(() => api.get<ClientCard[]>('/clients'))
const adding = ref(false)
const search = ref('')
const show = ref<'current' | 'archived'>('current')
const listed = computed(() =>
  (clients.value ?? []).filter((c) => c.active === (show.value === 'current') && `${c.name} ${c.contactName}`.toLowerCase().includes(search.value.trim().toLowerCase())),
)
</script>

<template>
  <PageHeader title="Clients" :description="can('billing') ? 'Everyone you work for, and how their hours stand' : 'The clients your teams look after'">
    <Button v-if="can('billing')" @click="adding = true"><PlusIcon />Add client</Button>
  </PageHeader>
  <ErrorNote :message="error" />
  <EmptyState v-if="clients && !clients.length" title="No clients yet" :description="can('billing') ? 'Add your first client, then a retainer or a project for them.' : 'A manager gives clients to your team.'">
    <Button v-if="can('billing')" @click="adding = true"><PlusIcon />Add client</Button>
  </EmptyState>
  <template v-else-if="clients">
    <div class="mb-3 flex flex-wrap gap-2">
      <InputGroup class="max-w-xs"><InputGroupInput v-model="search" type="search" placeholder="Search clients" aria-label="Search clients" /><InputGroupAddon><SearchIcon /></InputGroupAddon></InputGroup>
      <AppSelect v-if="clients.some((c) => !c.active)" v-model="show" :options="[{ value: 'current', label: 'Current' }, { value: 'archived', label: 'Archived' }]" class="w-32" aria-label="Which clients" />
    </div>
    <Card class="py-1">
      <CardContent>
        <ClientTable v-if="listed.length" :clients="listed" />
        <p v-else class="py-8 text-center text-muted-foreground">No clients match.</p>
      </CardContent>
    </Card>
  </template>
  <ClientDialog v-model:open="adding" @saved="(id) => router.push(`/clients/${id}`)" />
</template>
