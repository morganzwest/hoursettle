<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, useAction, useLoad } from '../api'
import AgreementForm from '../components/AgreementForm.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ModalDialog from '../components/ModalDialog.vue'
import { describe, longDate, today } from '../format'
import type { Agreement, Client } from '../types'

const router = useRouter()
const { data, error: loadError, reload } = useLoad(async () => {
  const [clients, agreements] = await Promise.all([api.get<Client[]>('/clients'), api.get<Agreement[]>('/agreements')])
  return { clients, agreements }
})
const agreementsOf = (c: Client) => data.value!.agreements.filter((a) => a.clientId === c.id)

const editing = ref(false)
const agreeing = ref<Client | null>(null)
const blank: Client = { id: 0, name: '', contactName: '', contactEmail: '', address: '', active: true }
const form = reactive({ ...blank })
function open(c: Client = blank) {
  Object.assign(form, c)
  error.value = ''
  editing.value = true
}

const { busy, error, run } = useAction()
const save = () =>
  run(async () => {
    await (form.id ? api.put(`/clients/${form.id}`, form) : api.post('/clients', form))
    editing.value = false
    await reload()
  })
</script>

<template>
  <div class="mt-7 mb-4 flex flex-wrap items-end justify-between gap-3">
    <h1>Clients</h1>
    <button class="btn" @click="open()">Add client</button>
  </div>
  <ErrorNote :message="loadError" />
  <p v-if="data && !data.clients.length">Add your first client, then set up what you have agreed with them.</p>
  <ul v-else-if="data" class="sheet divide-y divide-faint">
    <li v-for="c in data.clients" :key="c.id" class="grid gap-x-8 gap-y-3 px-4 py-4 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
      <div :class="{ 'text-soft': !c.active }">
        <h2>{{ c.name }}</h2>
        <p class="note">{{ [c.contactName, c.active ? '' : 'Archived'].filter(Boolean).join(', ') }}</p>
        <button class="note link" :aria-label="`Edit ${c.name}`" @click="open(c)">Edit details</button>
      </div>
      <div>
        <ul>
          <li v-for="a in agreementsOf(c)" :key="a.id" class="mb-2">
            <RouterLink :to="`/agreements/${a.id}`" class="link font-medium">{{ a.name }}</RouterLink>
            <p class="note">
              {{ describe(a) }}{{ a.end ? `, ${a.end < today() ? 'ended' : 'ends'} ${longDate(a.end)}` : '' }}
            </p>
          </li>
        </ul>
        <button v-if="c.active" class="link" :aria-label="`Add an agreement for ${c.name}`" @click="agreeing = c">Add agreement</button>
      </div>
    </li>
  </ul>

  <ModalDialog v-if="editing" :title="form.id ? 'Edit client' : 'Add client'" @close="editing = false">
    <form class="space-y-4" @submit.prevent="save">
      <label class="label">Name<input v-model="form.name" class="input" maxlength="100" required /></label>
      <label class="label">Contact name<input v-model="form.contactName" class="input" maxlength="100" /></label>
      <label class="label">Contact email<input v-model="form.contactEmail" class="input" type="email" /></label>
      <label class="label">Address, as it should appear on invoices<textarea v-model="form.address" class="input" maxlength="500" /></label>
      <label v-if="form.id" class="flex items-center gap-2"><input v-model="form.active" type="checkbox" class="size-4 accent-under" />Current client</label>
      <ErrorNote :message="error" />
      <div class="flex gap-2">
        <button class="btn" :disabled="busy">{{ form.id ? 'Save changes' : 'Add client' }}</button>
        <button type="button" class="btn btn-quiet" @click="editing = false">Cancel</button>
      </div>
    </form>
  </ModalDialog>
  <ModalDialog v-if="agreeing" :title="`Agreement with ${agreeing.name}`" @close="agreeing = null">
    <AgreementForm :client="agreeing" @saved="(id) => router.push(`/agreements/${id}`)" @cancel="agreeing = null" />
  </ModalDialog>
</template>
