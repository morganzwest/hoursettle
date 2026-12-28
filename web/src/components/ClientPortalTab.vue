<script setup lang="ts">
import { EllipsisIcon, EyeIcon, PlusIcon } from '@lucide/vue'
import { computed, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import { mediumDate } from '../format'
import { can, session } from '../session'
import type { Client, ClientPortal, Contact, PortalView } from '../types'
import AppDialog from './AppDialog.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import CopyField from './CopyField.vue'
import ErrorNote from './ErrorNote.vue'
import LeaveGuard from './LeaveGuard.vue'
import PortalViewForm from './PortalViewForm.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

const props = defineProps<{ client: Client }>()
const path = `/clients/${props.client.id}/portal`
const loading = useLoad(() => api.get<ClientPortal>(path))
const { data: portal, error: loadError, reload } = loading
const watchAgain = useWatching(loading, (p) => p.contacts.some((c) => c.emailStatus === 'waiting' && !c.emailProblem))

const form = reactive({ enabled: false, own: false, view: {} as PortalView })
const wanted = computed(() => ({ enabled: form.enabled, view: form.own ? form.view : null }))
const differs = (p: ClientPortal) => JSON.stringify(wanted.value) !== JSON.stringify({ enabled: p.enabled, view: p.view })
const changed = computed(() => portal.value && differs(portal.value))
// It loads again while an invite is on its way, which must not undo changes.
watch(portal, (p, before) => {
  if (p && !(before && differs(before))) Object.assign(form, { enabled: p.enabled, own: !!p.view, view: { ...(p.view ?? p.defaults) } })
})
const { busy, error, run } = useAction()
const save = async () => {
  if (busy.value) return
  if (await run(() => api.put(path, wanted.value))) {
    await reload()
    toast.success('Portal saved')
  } else {
    toast.error(error.value) // on a phone the note is out of sight
  }
  keepFocus()
}

const inviting = ref(false)
const link = ref('')
const person = reactive({ name: '', email: '' })
const inviteAction = useAction()
function startInvite() {
  const known = portal.value!.contacts.some((c) => c.email.toLowerCase() === props.client.contactEmail.toLowerCase())
  Object.assign(person, known ? { name: '', email: '' } : { name: props.client.contactName, email: props.client.contactEmail })
  link.value = inviteAction.error.value = ''
  inviting.value = true
}
const show = async (request: Promise<{ secret: string }>) => {
  link.value = `${portal.value!.url}/join/${(await request).secret}`
  await reload()
}
/** The email would lead nowhere while the portal is off. */
const canSend = computed(() => !!session.value?.email && !!portal.value?.companyOn && portal.value.enabled)
const sent = async (request: Promise<unknown>, email: string) => {
  await request
  inviting.value = false
  toast.success(`A link is on its way to ${email}`)
  watchAgain()
  await reload()
}
const invite = (send: boolean) =>
  inviteAction.run(() => {
    const request = api.post<{ secret: string }>(`/clients/${props.client.id}/contacts`, { ...person, send })
    return send ? sent(request, person.email) : show(request)
  })
const emailLink = (c: Contact) => run(() => sent(api.post(`/contacts/${c.id}/link`, { send: true }), c.email))
async function newLink(c: Contact) {
  Object.assign(person, { name: c.name, email: c.email })
  link.value = ''
  if (await run(() => show(api.post(`/contacts/${c.id}/link`)))) inviting.value = true
}
const doomed = ref<Contact>()
const removing = ref(false)
const remove = async () => {
  await api.delete(`/contacts/${doomed.value!.id}`)
  await reload()
}
const status = (c: Contact) => (c.emailStatus === 'failed' ? `Not emailed. ${c.emailProblem} Email a new one, or make a link.` : c.emailStatus === 'waiting' ? `Waiting to be emailed. ${c.emailProblem}`.trim() : c.lastSignInAt ? `Last signed in ${mediumDate(c.lastSignInAt.slice(0, 10))}` : c.joined ? 'Joined' : c.linkExpiresAt! < new Date().toISOString() ? 'Invite expired' : 'Invited')
</script>

<template>
  <LeaveGuard :changed="!!changed" />
  <ErrorNote :message="loadError || error" class="mb-3" />
  <p v-if="portal && !portal.companyOn" class="mb-3 rounded-xl bg-muted/70 px-4 py-3">
    The client portal is off for the whole company, so nobody can use it yet.
    <RouterLink v-if="can('admin')" to="/client-portal" class="underline underline-offset-4">Turn it on</RouterLink><template v-else>An admin can turn it on.</template>
  </p>
  <div v-if="portal" class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-3">
    <Card class="lg:col-span-2">
      <CardHeader>
        <CardTitle>People who can sign in</CardTitle>
        <CardDescription>They see {{ client.name }} and nothing else.</CardDescription>
        <CardAction><Button @click="startInvite"><PlusIcon />Invite</Button></CardAction>
      </CardHeader>
      <CardContent>
        <Table v-if="portal.contacts.length">
          <TableHeader><TableRow><TableHead>Name</TableHead><TableHead class="max-sm:hidden">Status</TableHead><TableHead><span class="sr-only">Actions</span></TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="c in portal.contacts" :key="c.id">
              <TableCell class="whitespace-normal"><p class="font-medium">{{ c.name }}</p><p class="wrap-anywhere text-muted-foreground">{{ c.email }}</p><p class="text-xs sm:hidden" :class="c.emailStatus === 'failed' ? 'text-destructive' : 'text-muted-foreground'">{{ status(c) }}</p></TableCell>
              <TableCell class="whitespace-normal max-sm:hidden" :class="c.emailStatus === 'failed' ? 'text-destructive' : 'text-muted-foreground'">{{ status(c) }}</TableCell>
              <TableCell class="text-right">
                <DropdownMenu>
                  <DropdownMenuTrigger as-child><Button variant="ghost" size="icon-sm" :disabled="busy" :aria-label="`Actions for ${c.name}`"><EllipsisIcon /></Button></DropdownMenuTrigger>
                  <DropdownMenuContent align="end" class="w-56">
                    <DropdownMenuItem v-if="canSend" @select="emailLink(c)">{{ c.joined ? 'Email a password link' : 'Email a new invite' }}</DropdownMenuItem>
                    <DropdownMenuItem @select="newLink(c)">{{ c.joined ? 'Make a password link' : 'Make a new link' }}</DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" @select="((doomed = c), (removing = true))">Remove</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="text-muted-foreground">Nobody yet. {{ canSend ? 'An invite is a link, by email.' : 'An invite is a link that you send them yourself.' }}</p>
      </CardContent>
    </Card>
    <Card>
      <CardHeader><CardTitle>Portal</CardTitle><CardAction><Button variant="outline" size="sm" as-child><RouterLink :to="`/clients/${client.id}/portal`"><EyeIcon />Preview</RouterLink></Button></CardAction></CardHeader>
      <CardContent>
        <form class="space-y-4" @submit.prevent="save">
          <SwitchField v-model="form.enabled" :label="`On for ${client.name}`" />
          <SwitchField v-model="form.own" label="Settings of their own" hint="Otherwise they see what every client sees." />
          <PortalViewForm v-if="form.own" v-model="form.view" class="border-t pt-4" />
          <Button :disabled="!changed" :aria-disabled="busy">Save changes</Button>
        </form>
      </CardContent>
    </Card>
  </div>

  <AppDialog v-model:open="inviting" :title="link ? 'Send them this link' : `Invite someone at ${client.name}`" :description="link ? `It lets ${person.name} choose a password. It works once, so send it to nobody else.` : undefined">
    <div v-if="link" class="space-y-4">
      <CopyField label="Link" :value="link" />
      <p v-if="!portal?.enabled || !portal.companyOn" class="text-over-text">It will not work until the portal is on{{ portal?.companyOn ? ` for ${client.name}` : '' }}.</p>
      <DialogFooter><Button @click="inviting = false">Done</Button></DialogFooter>
    </div>
    <form v-else class="space-y-4" @submit.prevent="invite(canSend)">
      <TextField v-model="person.name" label="Name" maxlength="100" required />
      <TextField v-model="person.email" label="Email" type="email" required />
      <ErrorNote :message="inviteAction.error.value" />
      <DialogFooter>
        <Button v-if="canSend" type="button" variant="outline" :aria-disabled="inviteAction.busy.value" :disabled="!person.name || !person.email" @click="invite(false)">Make a link instead</Button>
        <Button v-else type="button" variant="outline" @click="inviting = false">Cancel</Button>
        <Button :aria-disabled="inviteAction.busy.value">{{ canSend ? 'Send invite' : 'Create link' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
  <ConfirmDialog v-model:open="removing" :title="`Remove ${doomed?.name}?`" description="They are signed out at once and can no longer get in." confirm="Remove" destructive :action="remove" />
</template>
