<script setup lang="ts">
import { reactive } from 'vue'
import { useRouter } from 'vue-router'
import { api, useAction } from '../api'
import AuthCard from '../components/AuthCard.vue'
import ErrorNote from '../components/ErrorNote.vue'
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
  <AuthCard title="Set up Hoursettle">
    <form class="space-y-4" @submit.prevent="submit">
      <p class="note">This creates the first account, which is a manager. You can invite everyone else afterwards.</p>
      <label class="label">Company name<input v-model="form.company" class="input" autocomplete="organization" required autofocus /></label>
      <label class="label">Your name<input v-model="form.name" class="input" autocomplete="name" required /></label>
      <label class="label">Email<input v-model="form.email" class="input" type="email" autocomplete="username" required /></label>
      <label class="label">
        Password, at least 10 characters
        <input v-model="form.password" class="input" type="password" autocomplete="new-password" minlength="10" required />
      </label>
      <ErrorNote :message="error" />
      <button class="btn w-full" :disabled="busy">Create account</button>
    </form>
  </AuthCard>
</template>
