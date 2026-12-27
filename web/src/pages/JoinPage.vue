<script setup lang="ts">
import { reactive } from 'vue'
import { useRouter } from 'vue-router'
import { api, useAction, useLoad } from '../api'
import AuthCard from '../components/AuthCard.vue'
import ErrorNote from '../components/ErrorNote.vue'
import { session } from '../session'
import type { Session } from '../types'

const props = defineProps<{ secret: string }>()
const router = useRouter()
const path = '/links/' + encodeURIComponent(props.secret)
const { data: link, error: linkError } = useLoad(() => api.get<{ email: string; reset: boolean }>(path))
const form = reactive({ name: '', password: '' })
const { busy, error, run } = useAction()
const submit = () =>
  run(async () => {
    session.value = await api.post<Session>(path, form)
    await router.push('/')
  })
</script>

<template>
  <AuthCard :title="link?.reset ? 'Choose a new password' : 'Join Hoursettle'">
    <ErrorNote :message="linkError" />
    <form v-if="link" class="space-y-4" @submit.prevent="submit">
      <label class="label">Email<input class="input" :value="link.email" autocomplete="username" readonly /></label>
      <label v-if="!link.reset" class="label">Your name<input v-model="form.name" class="input" autocomplete="name" required /></label>
      <label class="label">
        Password, at least 10 characters
        <input v-model="form.password" class="input" type="password" autocomplete="new-password" minlength="10" required />
      </label>
      <ErrorNote :message="error" />
      <button class="btn w-full" :disabled="busy">{{ link.reset ? 'Save password' : 'Create account' }}</button>
    </form>
  </AuthCard>
</template>
