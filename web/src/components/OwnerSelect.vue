<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { api, useAction } from '../api'
import { can, user } from '../session'
import type { ClientTeam, Team } from '../types'
import AppSelect from './AppSelect.vue'

// Who on a team looks after a client. Leads and managers can change it.
const props = defineProps<{ client: { id: number; name: string }; assigned: ClientTeam; team?: Team }>()
const emit = defineEmits<{ changed: [] }>()

const editable = computed(() => !!props.team && (can('billing') || !!user.value?.teams.some((t) => t.id === props.assigned.teamId && t.lead)))
const options = computed(() => [
  { value: null as number | null, label: 'Nobody yet' },
  ...(props.team?.members.filter((m) => m.active || m.userId === props.assigned.ownerId) ?? []).map((m) => ({ value: m.userId as number | null, label: m.name })),
])
const owner = ref(props.assigned.ownerId)
watch(() => props.assigned.ownerId, (id) => (owner.value = id))

const { busy, error, run } = useAction()
async function change(id: number | null | undefined) {
  owner.value = id ?? null
  const ok = await run(() => api.put(`/clients/${props.client.id}/teams/${props.assigned.teamId}`, { ownerId: owner.value }))
  if (ok) emit('changed')
  else {
    owner.value = props.assigned.ownerId
    toast.error(error.value)
  }
}
</script>

<template>
  <AppSelect v-if="editable" :model-value="owner" :options="options" size="sm" class="min-w-32" :disabled="busy" :aria-label="`Who in ${assigned.name} looks after ${client.name}`" @update:model-value="change" />
  <span v-else :class="{ 'text-muted-foreground': !assigned.ownerId }">{{ assigned.ownerName || 'Nobody yet' }}</span>
</template>
