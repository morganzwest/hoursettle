<script setup lang="ts">
import { EllipsisIcon, PlusIcon } from '@lucide/vue'
import { reactive, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import AppDialog from '../components/AppDialog.vue'
import AppSelect from '../components/AppSelect.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import CopyField from '../components/CopyField.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import PersonAvatar from '../components/PersonAvatar.vue'
import TextField from '../components/TextField.vue'
import { shortDate } from '../format'
import { can, roleNames, session, user } from '../session'
import type { People, Person, Role, Team } from '../types'

const loading = useLoad(async () => {
  const [people, teams] = await Promise.all([api.get<People>('/people'), api.get<Team[]>('/teams')])
  return { ...people, teams }
})
const { data, error: loadError, reload } = loading
const watchAgain = useWatching(loading, (d) => d.invites.some((i) => i.emailStatus === 'waiting' && !i.emailProblem))
const roles: { value: Role; label: string; hint: string }[] = [
  { value: 'member', label: 'Member', hint: 'Logs time. Sees clients only through a team.' },
  { value: 'manager', label: 'Manager', hint: 'Every client, agreement and invoice, and month end.' },
  { value: 'admin', label: 'Admin', hint: 'Everything, with people and authentication.' },
]
function protection({ protection: p }: Person) {
  if (!p) return []
  return [p.password && 'Password', p.codes && 'Codes', p.passkeys && (p.passkeys === 1 ? 'Passkey' : `${p.passkeys} passkeys`), p.sso && 'SSO', p.scim && 'SCIM'].filter((x) => x !== false && x !== 0)
}

const { busy, error, run } = useAction()
const update = async (p: Person, change: Partial<Pick<Person, 'role' | 'active'>>) => {
  await run(() => api.put(`/people/${p.id}`, { role: p.role, active: p.active, ...change }))
  await reload()
}

// One question at a time about one person.
const asking = ref(false)
const question = ref({ title: '', description: '', confirm: '', action: async () => {} })
function ask(title: string, description: string, confirm: string, action: () => Promise<unknown>) {
  question.value = { title, description, confirm, action: async () => { await action(); await reload() } }
  asking.value = true
}
const deactivate = (p: Person) =>
  ask(`Deactivate ${p.name}?`, 'They are signed out and cannot sign in. Their time stays. You can turn the account back on later.', 'Deactivate', () => api.put(`/people/${p.id}`, { role: p.role, active: false }))
const resetSignIn = (p: Person) =>
  ask(`Remove ${p.name}'s passkeys and codes?`, 'For someone who has lost their phone or device. They are signed out, and can set these up again after signing in with their password or SSO.', 'Remove them', () => api.post(`/people/${p.id}/reset-sign-in`))

const link = reactive({ open: false, title: '', url: '' })
const showLink = (title: string, secret: string) => Object.assign(link, { open: true, title, url: `${location.origin}/join/${secret}` })
const emailReset = async (p: Person) => {
  if (await run(() => api.post(`/people/${p.id}/reset`, { send: true }))) toast.success(`A password link is on its way to ${p.email}`)
}
const reset = (p: Person) => run(async () => showLink(`Password link for ${p.name}`, (await api.post<{ secret: string }>(`/people/${p.id}/reset`)).secret))

const inviting = ref(false)
const invite = reactive({ email: '', role: 'member' as Role, teamId: null as number | null })
const inviteAction = useAction()
function startInvite() {
  Object.assign(invite, { email: '', role: 'member', teamId: null })
  inviteAction.error.value = ''
  inviting.value = true
}
const sendInvite = (send: boolean) =>
  inviteAction.run(async () => {
    const { secret } = await api.post<{ secret: string }>('/invites', { ...invite, send })
    inviting.value = false
    if (send) watchAgain()
    if (send) toast.success(`An invite is on its way to ${invite.email}`)
    else showLink(`Invite for ${invite.email}`, secret)
    await reload()
  })
const cancelInvite = async (id: number) => {
  if (await run(() => api.delete(`/invites/${id}`))) toast.success('Invite cancelled')
  await reload()
  keepFocus()
}
</script>

<template>
  <PageHeader title="People">
    <Button v-if="can('admin')" @click="startInvite"><PlusIcon />Invite someone</Button>
  </PageHeader>
  <ErrorNote class="mb-3" :message="loadError || error" />
  <PageLoading v-if="!data && !loadError" />
  <template v-if="data">
    <Card>
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead><TableHead class="max-xl:hidden">Email</TableHead><TableHead>Role</TableHead><TableHead class="max-md:hidden">Teams</TableHead>
              <TableHead v-if="can('admin')" class="max-lg:hidden">Signs in with</TableHead><TableHead v-if="can('admin')"><span class="sr-only">Actions</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="p in data.users" :key="p.id">
              <TableCell>
                <div class="flex items-center gap-2" :class="{ 'opacity-60': !p.active }">
                  <PersonAvatar :name="p.name" class="size-6 max-sm:hidden" />
                  <div class="min-w-0">
                    <p class="flex items-center gap-1.5 font-medium">{{ p.name }}<Badge v-if="!p.active" variant="outline">Deactivated</Badge></p>
                    <p class="max-w-32 truncate text-xs text-muted-foreground sm:max-w-60 xl:hidden">{{ p.email }}</p>
                  </div>
                </div>
              </TableCell>
              <TableCell class="text-muted-foreground max-xl:hidden">{{ p.email }}</TableCell>
              <TableCell>
                <AppSelect v-if="can('admin') && p.active" :key="p.role + data.users.length" :model-value="p.role" :options="roles" size="sm" class="w-28" :disabled="busy" :aria-label="`Role for ${p.name}`" @update:model-value="update(p, { role: $event! })" />
                <template v-else>{{ roleNames[p.role] }}</template>
              </TableCell>
              <TableCell class="text-muted-foreground max-md:hidden">{{ p.teams.map((t) => t.name + (t.lead ? ' (lead)' : '')).join(', ') || 'None' }}</TableCell>
              <TableCell v-if="can('admin')" class="max-lg:hidden">
                <div class="flex flex-wrap gap-1"><Badge v-for="b in protection(p)" :key="String(b)" variant="secondary">{{ b }}</Badge></div>
              </TableCell>
              <TableCell v-if="can('admin')" class="text-right">
                <DropdownMenu>
                  <DropdownMenuTrigger as-child><Button variant="ghost" size="icon-sm" :aria-label="`Actions for ${p.name}`"><EllipsisIcon /></Button></DropdownMenuTrigger>
                  <DropdownMenuContent align="end" class="w-60">
                    <template v-if="p.active">
                      <DropdownMenuItem v-if="session?.email" @select="emailReset(p)">Email a password link</DropdownMenuItem>
                      <DropdownMenuItem @select="reset(p)">Make a password link</DropdownMenuItem>
                      <DropdownMenuItem v-if="p.protection?.codes || p.protection?.passkeys" @select="resetSignIn(p)">Remove passkeys and codes</DropdownMenuItem>
                      <template v-if="p.id !== user?.id">
                        <DropdownMenuSeparator />
                        <DropdownMenuItem variant="destructive" @select="deactivate(p)">Deactivate</DropdownMenuItem>
                      </template>
                    </template>
                    <DropdownMenuItem v-else @select="update(p, { active: true })">Activate</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>

    <Card v-if="data.invites.length" class="mt-10 border-t pt-8">
      <CardHeader><CardTitle>Waiting to join</CardTitle></CardHeader>
      <CardContent>
        <ul class="divide-y">
          <li v-for="i in data.invites" :key="i.id" class="flex items-center justify-between gap-3 py-1.5 first:pt-0 last:pb-0">
            <div class="min-w-0">
              <p class="font-medium wrap-anywhere">{{ i.email }}</p>
              <p class="text-xs text-muted-foreground">{{ roleNames[i.role] }}{{ i.team ? `, ${i.team}` : '' }}. Link works until {{ shortDate(i.expiresAt.slice(0, 10)) }}</p>
              <p v-if="i.emailStatus === 'failed'" class="text-xs text-destructive">Not emailed. {{ i.emailProblem }} Invite them again, or make a link.</p>
              <p v-else-if="i.emailStatus === 'waiting'" class="text-xs text-muted-foreground">Waiting to be emailed. {{ i.emailProblem }}</p>
            </div>
            <Button v-if="can('admin')" variant="ghost" size="sm" :disabled="busy" :aria-label="`Cancel the invite for ${i.email}`" @click="cancelInvite(i.id)">Cancel</Button>
          </li>
        </ul>
      </CardContent>
    </Card>
  </template>

  <AppDialog v-model:open="inviting" title="Invite someone" :description="session?.email ? 'They get a link by email. It works once, for a week.' : 'You get a link to send them. It works once.'">
    <form class="space-y-4" @submit.prevent="sendInvite(!!session?.email)">
      <TextField v-model="invite.email" label="Email" type="email" required />
      <FormField v-slot="{ id }" label="Role"><AppSelect :id="id" v-model="invite.role" :options="roles" /></FormField>
      <FormField v-if="data?.teams.length" v-slot="{ id }" label="Team" hint="You can add them to more teams later.">
        <AppSelect :id="id" v-model="invite.teamId" :options="[{ value: null, label: 'No team' }, ...data.teams.map((t) => ({ value: t.id, label: t.name }))]" />
      </FormField>
      <ErrorNote :message="inviteAction.error.value" />
      <DialogFooter v-if="session?.email">
        <Button type="button" variant="outline" :aria-disabled="inviteAction.busy.value" :disabled="!invite.email" @click="sendInvite(false)">Make a link instead</Button>
        <Button :aria-disabled="inviteAction.busy.value">Send invite</Button>
      </DialogFooter>
      <Button v-else class="w-full" :aria-disabled="inviteAction.busy.value">Create invite link</Button>
    </form>
  </AppDialog>
  <AppDialog v-model:open="link.open" :title="link.title" description="Send this to them privately. It works once, and is not shown again.">
    <CopyField label="Link" :value="link.url" />
    <Button @click="link.open = false">Done</Button>
  </AppDialog>
  <ConfirmDialog v-model:open="asking" v-bind="question" destructive />
</template>
