<script setup lang="ts">
import { reactive, ref } from 'vue'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import { longDate } from '../format'
import { user } from '../session'
import type { Role, Team, User } from '../types'

const { data: team, error: loadError, reload } = useLoad(() => api.get<Team>('/team'))
const { busy, error, run } = useAction()
const form = reactive({ email: '', role: 'member' as Role })

const link = ref<{ for: string; reset: boolean; url: string } | null>(null)
const copied = ref(false)
function showLink(email: string, secret: string, reset: boolean) {
  link.value = { for: email, reset, url: `${location.origin}/join/${secret}` }
  copied.value = false
}
const copy = () =>
  run(async () => {
    await navigator.clipboard.writeText(link.value!.url)
    copied.value = true
  })

const invite = () =>
  run(async () => {
    const { secret } = await api.post<{ secret: string }>('/invites', form)
    showLink(form.email, secret, false)
    form.email = ''
    await reload()
  })
const reset = (u: User) =>
  run(async () => showLink(u.email, (await api.post<{ secret: string }>(`/team/${u.id}/reset`)).secret, true))
const update = (u: User, change: Partial<User>) =>
  run(async () => {
    try {
      await api.put(`/team/${u.id}`, { role: u.role, active: u.active, ...change })
    } finally {
      await reload()
    }
  })
const cancel = (id: number) => run(async () => { await api.delete(`/invites/${id}`); await reload() })
</script>

<template>
  <h1 class="mt-7 mb-4">Team</h1>
  <form class="sheet mb-4 grid items-end gap-3 p-4 sm:grid-cols-[minmax(0,1fr)_12rem_auto]" @submit.prevent="invite">
    <label class="label">Email<input v-model="form.email" class="input" type="email" required /></label>
    <label class="label">
      Role
      <select v-model="form.role" class="input"><option value="member">Member</option><option value="manager">Manager</option></select>
    </label>
    <button class="btn" :disabled="busy">Create invite link</button>
    <p class="note sm:col-span-full">Members log time and see hours left. Managers also see money, run billing and manage the team.</p>
  </form>
  <ErrorNote class="mb-4" :message="error || loadError" />
  <div v-if="link" role="status" class="sheet mb-4 space-y-2 p-4">
    <p>
      Send this link to <b>{{ link.for }}</b>. It works once, for {{ link.reset ? '24 hours' : '7 days' }}, and is not shown again.
    </p>
    <div class="flex gap-2">
      <input class="input !mt-0" :value="link.url" readonly aria-label="Link" @focus="($event.target as HTMLInputElement).select()" />
      <button class="btn btn-quiet" @click="copy">{{ copied ? 'Copied' : 'Copy' }}</button>
    </div>
  </div>

  <ul v-if="team" class="sheet divide-y divide-faint">
    <li v-for="u in team.users" :key="u.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3" :class="{ 'text-soft': !u.active }">
      <div class="min-w-48 flex-1">
        <b class="font-semibold">{{ u.name }}</b>
        <p class="note">{{ u.email }}{{ u.active ? '' : ', account off' }}</p>
      </div>
      <template v-if="u.id === user?.id"><span>{{ u.role === 'manager' ? 'Manager' : 'Member' }}, you</span></template>
      <template v-else>
        <select
          class="input !mt-0 !w-auto"
          :aria-label="`Role for ${u.name}`"
          :value="u.role"
          :disabled="busy || !u.active"
          @change="update(u, { role: ($event.target as HTMLSelectElement).value as Role })"
        >
          <option value="member">Member</option>
          <option value="manager">Manager</option>
        </select>
        <button v-if="u.active" class="btn btn-quiet" :disabled="busy" @click="reset(u)">Reset password</button>
        <button class="btn btn-quiet" :disabled="busy" @click="update(u, { active: !u.active })">{{ u.active ? 'Turn off' : 'Turn on' }}</button>
      </template>
    </li>
    <li v-for="i in team.invites" :key="'i' + i.id" class="flex flex-wrap items-center gap-4 px-4 py-3 text-soft">
      <div class="min-w-48 flex-1">
        {{ i.email }}
        <p class="note">Invited as a {{ i.role }}, until {{ longDate(i.expiresAt.slice(0, 10)) }}</p>
      </div>
      <button class="btn btn-quiet" :disabled="busy" @click="cancel(i.id)">Cancel invite</button>
    </li>
  </ul>
</template>
