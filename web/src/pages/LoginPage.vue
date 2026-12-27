<script setup lang="ts">
import { reactive } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, useAction } from '../api'
import AuthCard from '../components/AuthCard.vue'
import ErrorNote from '../components/ErrorNote.vue'
import { session } from '../session'
import type { Session } from '../types'

const route = useRoute()
const router = useRouter()
const form = reactive({ email: '', password: '' })
const { busy, error, run } = useAction()

const submit = () =>
  run(async () => {
    session.value = await api.post<Session>('/login', form)
    const next = route.query.next
    // Only ever a path within the app.
    await router.push(typeof next === 'string' && /^\/(?![/\\])/.test(next) ? next : '/')
  })
</script>

<template>
  <AuthCard title="Sign in">
    <form class="space-y-4" @submit.prevent="submit">
      <label class="label">Email<input v-model="form.email" class="input" type="email" autocomplete="username" required autofocus /></label>
      <label class="label">Password<input v-model="form.password" class="input" type="password" autocomplete="current-password" required /></label>
      <ErrorNote :message="error" />
      <button class="btn w-full" :disabled="busy">Sign in</button>
      <p class="note">Forgotten your password? Ask a manager for a reset link.</p>
    </form>
  </AuthCard>
</template>
