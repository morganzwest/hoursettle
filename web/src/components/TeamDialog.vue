<script setup lang="ts">
import { XIcon } from '@lucide/vue'
import { computed, reactive, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { FieldLegend, FieldSet } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'
import { api, useAction, useLoad } from '../api'
import type { People, Team, TeamKind } from '../types'
import AppCombobox from './AppCombobox.vue'
import AppDialog from './AppDialog.vue'
import AppSelect from './AppSelect.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import { people } from './options'
import PersonAvatar from './PersonAvatar.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

const props = defineProps<{ team?: Team }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()

const { data: everyone } = useLoad(async () => (await api.get<People>('/people')).users)
const form = reactive({ name: '', kind: 'success' as TeamKind, seesMoney: false, members: [] as { userId: number; name: string; lead: boolean }[] })
const others = computed(() => people((everyone.value ?? []).filter((u) => u.active && !form.members.some((m) => m.userId === u.id))))
const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  const t = props.team
  Object.assign(form, {
    name: t?.name ?? '', kind: t?.kind ?? 'success', seesMoney: t?.seesMoney ?? false,
    members: t?.members.map(({ userId, name, lead }) => ({ userId, name, lead })) ?? [],
  })
  error.value = ''
}, { immediate: true })

const kinds = [
  { value: 'sales' as TeamKind, label: 'Sales' },
  { value: 'success' as TeamKind, label: 'Customer success' },
]
const add = (id?: number) => {
  const u = everyone.value?.find((p) => p.id === id)
  if (u) form.members.push({ userId: u.id, name: u.name, lead: !form.members.length })
}
const save = () =>
  run(async () => {
    const body = { ...form, members: form.members.map(({ userId, lead }) => ({ userId, lead })) }
    await (props.team ? api.put(`/teams/${props.team.id}`, body) : api.post('/teams', body))
    open.value = false
    emit('saved')
  })
</script>

<template>
  <AppDialog v-model:open="open" :title="team ? 'Edit team' : 'Create team'">
    <form class="space-y-4" @submit.prevent="save">
      <div class="grid gap-4 sm:grid-cols-2">
        <TextField v-model="form.name" label="Name" maxlength="60" required />
        <FormField v-slot="{ id }" label="Kind"><AppSelect :id="id" v-model="form.kind" :options="kinds" /></FormField>
      </div>
      <SwitchField v-model="form.seesMoney" label="Can see money" hint="Fees, rates and invoices for the clients this team looks after." />
      <FieldSet>
        <FieldLegend variant="label">People</FieldLegend>
        <ul v-if="form.members.length" class="divide-y rounded-lg border">
          <li v-for="(m, i) in form.members" :key="m.userId" class="flex items-center gap-2.5 px-2.5 py-2">
            <PersonAvatar :name="m.name" />
            <span class="min-w-0 flex-1 truncate">{{ m.name }}</span>
            <label class="flex items-center gap-2 text-xs text-muted-foreground">Lead<Switch v-model="m.lead" size="sm" /></label>
            <Button v-if="!team?.synced" type="button" variant="ghost" size="icon-sm" :aria-label="`Remove ${m.name}`" @click="form.members.splice(i, 1)"><XIcon /></Button>
          </li>
        </ul>
        <p v-if="team?.synced" class="text-xs text-muted-foreground">Your identity provider decides who is on this team.</p>
        <AppCombobox v-else :model-value="undefined" :options="others" placeholder="Add someone" search="Search people" aria-label="Add someone" @update:model-value="add" />
        <p class="text-xs text-muted-foreground">Leads choose who on the team looks after each client.</p>
      </FieldSet>
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :disabled="busy">{{ team ? 'Save changes' : 'Create team' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
