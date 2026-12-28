import { computed, ref } from 'vue'
import { api } from './api'
import { leaveTo, mayLeave } from './leaving'
import type { Role, Scope, Session, TeamKind } from './types'

export const session = ref<Session | null>(null)
export const user = computed(() => session.value?.user ?? null)

/** Whether the user can reach a part of Hoursettle. The API decides for itself. */
export const can = (scope: Scope) => user.value?.scopes.includes(scope) ?? false

export const roleNames: Record<Role, string> = { member: 'Member', manager: 'Manager', admin: 'Admin' }
export const teamKinds: Record<TeamKind, string> = { sales: 'Sales', success: 'Customer success' }

export async function loadSession(): Promise<Session> {
  return (session.value ??= await api.get<Session>('/session'))
}

export async function signOut(next = '') {
  if (!(await mayLeave())) return // first, as nothing can be saved afterwards
  await api.post('/logout')
  // A full load clears everything the last person was looking at.
  leaveTo('/login' + (next && '?next=' + encodeURIComponent(next)))
}
