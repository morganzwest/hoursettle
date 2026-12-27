import { computed, ref } from 'vue'
import { api } from './api'
import type { Session } from './types'

export const session = ref<Session | null>(null)
export const user = computed(() => session.value?.user ?? null)
export const isManager = computed(() => user.value?.role === 'manager')

export async function loadSession(): Promise<Session> {
  return (session.value ??= await api.get<Session>('/session'))
}

export async function signOut() {
  await api.post('/logout')
  // A full load clears everything the last person was looking at.
  location.assign('/login')
}
