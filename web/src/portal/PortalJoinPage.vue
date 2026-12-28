<script setup lang="ts">
import { reactive, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import type { Contact } from '../types'
import PortalFrame from './PortalFrame.vue'
import { loadPortal, portal } from './session'

const props = defineProps<{ secret: string }>()
const router = useRouter()
const path = '/portal/links/' + encodeURIComponent(props.secret)
const { data: contact, error: linkError } = useLoad(() => api.get<Contact>(path))
document.title = portal.value!.company ?? 'Client portal'
const form = reactive({ name: '', password: '' })
watch(contact, (c) => (form.name = c?.name ?? ''))
const { busy, error, run } = useAction()
const submit = () =>
  run(async () => {
    await api.post(path, form)
    await loadPortal(true)
    await router.push('/portal')
  })
</script>

<template>
  <PortalFrame :title="contact?.joined ? 'Choose a new password' : 'Welcome'" :description="contact ? `${contact.clientName}, ${contact.email}` : undefined">
    <ErrorNote :message="linkError" />
    <form v-if="contact" class="space-y-4" @submit.prevent="submit">
      <input type="email" :value="contact.email" autocomplete="username" hidden readonly />
      <TextField v-model="form.name" label="Your name" autocomplete="name" maxlength="100" required />
      <TextField v-model="form.password" label="Password" hint="At least 10 characters." type="password" autocomplete="new-password" minlength="10" required autofocus />
      <ErrorNote :message="error" />
      <Button class="w-full" size="lg" :disabled="busy">{{ contact.joined ? 'Save password' : 'Continue' }}</Button>
    </form>
  </PortalFrame>
</template>
