<script setup lang="ts">
import { reactive } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import AuthLayout from '../components/AuthLayout.vue'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import { session } from '../session'
import type { Session } from '../types'

const router = useRouter()
const form = reactive({ company: '', name: '', email: '', password: '' })
const { busy, error, run } = useAction()
const submit = () =>
  run(async () => {
    session.value = await api.post<Session>('/setup', form)
    await router.push('/clients')
  })
</script>

<template>
  <AuthLayout title="Set up Hoursettle" description="This creates the first account, which is an admin. You can invite everyone else afterwards.">
    <form class="space-y-4" @submit.prevent="submit">
      <TextField v-model="form.company" label="Company name" autocomplete="organization" required autofocus />
      <TextField v-model="form.name" label="Your name" autocomplete="name" required />
      <TextField v-model="form.email" label="Email" type="email" autocomplete="username" required />
      <TextField v-model="form.password" label="Password" hint="At least 10 characters." type="password" autocomplete="new-password" minlength="10" required />
      <ErrorNote :message="error" />
      <Button class="w-full" size="lg" :disabled="busy">Create account</Button>
    </form>
  </AuthLayout>
</template>
