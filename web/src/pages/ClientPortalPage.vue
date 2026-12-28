<script setup lang="ts">
import { EyeIcon } from '@lucide/vue'
import { api, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import PortalHome from '../portal/PortalHome.vue'
import type { ClientDetail } from '../types'

const props = defineProps<{ id: string }>()
const { data: client, error } = useLoad(() => api.get<ClientDetail>('/clients/' + props.id))
</script>

<template>
  <PageHeader title="Portal" :trail="[['/clients', 'Clients'], [`/clients/${id}?tab=portal`, client?.name ?? 'Client']]" />
  <ErrorNote :message="error" />
  <div class="mx-auto max-w-6xl text-sm">
    <p v-if="client" class="mb-8 flex items-center gap-2 rounded-xl bg-muted/70 px-4 py-3"><EyeIcon class="size-4 shrink-0 text-muted-foreground" />This is what people at {{ client.name }} see.</p>
    <PortalHome :api="`/clients/${id}/portal/preview`" invoices="/invoices" preview />
  </div>
</template>
