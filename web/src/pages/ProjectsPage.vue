<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import ModalDialog from '../components/ModalDialog.vue'
import { isManager } from '../session'
import type { Agreement, Client, Project, Team } from '../types'

const { data: projects, error: loadError, reload } = useLoad(() => api.get<Project[]>('/projects'))
const { data: choices } = useLoad(async () => {
  if (!isManager.value) return null
  const [clients, agreements, team] = await Promise.all([
    api.get<Client[]>('/clients'),
    api.get<Agreement[]>('/agreements'),
    api.get<Team>('/team'),
  ])
  return { clients, agreements, users: team.users }
})

const editing = ref(false)
const form = reactive({ id: 0, name: '', clientId: null as number | null, agreementId: null as number | null, active: true, memberIds: [] as number[] })
const agreements = computed(() => choices.value?.agreements.filter((a) => a.clientId === form.clientId) ?? [])
const people = computed(() => choices.value?.users.filter((u) => u.active || form.memberIds.includes(u.id)) ?? [])
const names = (p: Project) =>
  choices.value?.users.filter((u) => p.memberIds.includes(u.id)).map((u) => u.name.split(' ')[0]).join(', ') || 'Nobody yet'

function open(p?: Project) {
  Object.assign(form, p ? { ...p, memberIds: [...p.memberIds] } : { id: 0, name: '', clientId: null, agreementId: null, active: true, memberIds: [] })
  error.value = ''
  editing.value = true
}
watch(
  () => form.clientId,
  () => {
    if (!agreements.value.some((a) => a.id === form.agreementId)) form.agreementId = agreements.value[0]?.id ?? null
  },
)

const { busy, error, run } = useAction()
const save = () =>
  run(async () => {
    const { id, name, clientId, agreementId, active, memberIds } = form
    const body = { name, clientId, agreementId, active, memberIds }
    await (id ? api.put(`/projects/${id}`, body) : api.post('/projects', body))
    editing.value = false
    await reload()
  })
</script>

<template>
  <div class="mt-7 mb-4 flex flex-wrap items-end justify-between gap-3">
    <h1>Projects</h1>
    <button v-if="isManager" class="btn" :disabled="!choices" @click="open()">Add project</button>
  </div>
  <ErrorNote :message="loadError" />
  <p v-if="projects && !projects.length">
    {{ isManager ? 'Add a project so people have something to log time to.' : 'You are not on any projects yet. Ask a manager to add you to one.' }}
  </p>
  <ul v-else-if="projects" class="sheet divide-y divide-faint">
    <li v-for="p in projects" :key="p.id" class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-4 px-4 py-3 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1fr)_auto]" :class="{ 'text-soft': !p.active }">
      <div>
        <b class="font-semibold">{{ p.name }}</b>
        <p class="note">{{ p.clientName || 'Internal work' }}{{ p.active ? '' : ', archived' }}</p>
      </div>
      <span class="max-sm:hidden">{{ p.agreementName || 'Not billable' }}</span>
      <span class="max-sm:hidden">{{ isManager && choices ? names(p) : '' }}</span>
      <button v-if="isManager" class="btn btn-quiet" :disabled="!choices" :aria-label="`Edit ${p.name}`" @click="open(p)">Edit</button>
    </li>
  </ul>

  <ModalDialog v-if="editing && choices" :title="form.id ? 'Edit project' : 'Add project'" @close="editing = false">
    <form class="space-y-4" @submit.prevent="save">
      <label class="label">Name<input v-model="form.name" class="input" maxlength="100" required /></label>
      <label class="label">
        Client
        <select v-model="form.clientId" class="input" :disabled="!!form.id">
          <option :value="null">None, this is internal work</option>
          <option v-for="c in choices.clients.filter((c) => c.active || c.id === form.clientId)" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
      </label>
      <label v-if="form.clientId" class="label">
        Agreement
        <select v-model="form.agreementId" class="input">
          <option :value="null">None, so its time is never billable</option>
          <option v-for="a in agreements" :key="a.id" :value="a.id">{{ a.name }}</option>
        </select>
        <span v-if="form.id" class="mt-1 block">Time already logged stays with its current agreement.</span>
      </label>
      <fieldset>
        <legend class="label mb-1">Who can log time to it</legend>
        <div class="grid gap-1.5 sm:grid-cols-2">
          <label v-for="u in people" :key="u.id" class="flex items-center gap-2">
            <input v-model="form.memberIds" type="checkbox" :value="u.id" class="size-4 accent-under" />{{ u.name }}
          </label>
        </div>
        <p class="note mt-1.5">Managers can log time to any project.</p>
      </fieldset>
      <label v-if="form.id" class="flex items-center gap-2">
        <input v-model="form.active" type="checkbox" class="size-4 accent-under" />Open for new time
      </label>
      <ErrorNote :message="error" />
      <div class="flex gap-2">
        <button class="btn" :disabled="busy">{{ form.id ? 'Save changes' : 'Add project' }}</button>
        <button type="button" class="btn btn-quiet" @click="editing = false">Cancel</button>
      </div>
    </form>
  </ModalDialog>
</template>
