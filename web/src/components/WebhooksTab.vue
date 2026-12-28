<script setup lang="ts">
import { computed, nextTick, reactive, ref, useTemplateRef, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogFooter } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad } from '../api'
import type { Webhook } from '../types'
import AppDialog from './AppDialog.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import CopyField from './CopyField.vue'
import EmptyState from './EmptyState.vue'
import ErrorNote from './ErrorNote.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'
import { eventNames } from '../connections'
import { listed, moment } from '../format'
import WebhookMessages from './WebhookMessages.vue'

const adding = defineModel<boolean>('adding', { required: true })
const { data: hooks, error: loadError, reload } = useLoad(() => api.get<Webhook[]>('/webhooks'))
const openId = ref<number>()
const opened = computed(() => hooks.value?.find((h) => h.id === openId.value))
const messages = useTemplateRef<HTMLElement>('messages')
/** The messages are under the whole list, which may be long. */
async function toggleOpen(id: number) {
  openId.value = id === openId.value ? undefined : id
  await nextTick()
  messages.value?.scrollIntoView({ block: 'nearest' })
  messages.value?.focus({ preventScroll: true })
}

const groups = [
  ['Clients', ['client.added', 'client.changed']],
  ['Projects', ['project.added', 'project.changed']],
  ['Months', ['month.closed', 'month.reopened']],
  ['Invoices', ['invoice.issued', 'invoice.paid', 'invoice.unpaid', 'invoice.voided']],
] as const
const all = groups.flatMap(([, events]) => events as readonly string[])
const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
/** Short, for the list: "Invoices, client added". */
const about = (h: Webhook) => {
  if (h.events.length === all.length) return 'Everything'
  const parts = groups.flatMap(([name, events]) => {
    const some = events.filter((e) => h.events.includes(e))
    return some.length === events.length ? [name.toLowerCase()] : some.map((e) => eventNames[e]!.toLowerCase())
  })
  return capital(listed(parts))
}

const editing = ref<Webhook>()
const form = reactive({ url: '', events: [] as string[], enabled: true })
const { busy, error, run } = useAction()
const dialog = computed({
  get: () => adding.value || !!editing.value,
  set: (open) => {
    if (!open) adding.value = !!(editing.value = undefined)
  },
})
watch(dialog, (now) => {
  error.value = ''
  const h = editing.value
  if (now) Object.assign(form, h ? { url: h.url, events: [...h.events], enabled: h.enabled } : { url: '', events: [], enabled: true })
})
const toggle = (e: string, on: boolean) => (form.events = all.filter((x) => (x === e ? on : form.events.includes(x))))

const made = reactive({ open: false, secret: '' })
const save = () => {
  if (!form.events.length) return void (error.value = 'Choose at least one thing to tell it about.')
  return run(async () => {
    const h = editing.value
    if (h) await api.put(`/webhooks/${h.id}`, form)
    else {
      const { id, secret } = await api.post<{ id: number; secret: string }>('/webhooks', form)
      Object.assign(made, { open: true, secret })
      openId.value = id
    }
    dialog.value = false
    if (h) toast.success('Address saved')
    await reload()
  })
}
watch(() => made.open, (open) => {
  if (open) return
  made.secret = ''
  keepFocus()
})

const replacing = ref(false)
const replace = async () => {
  const { secret } = await api.post<{ secret: string }>(`/webhooks/${openId.value}/secret`)
  Object.assign(made, { open: true, secret })
}
const deleting = ref(false)
const remove = async () => {
  await api.delete(`/webhooks/${openId.value}`)
  openId.value = undefined
  toast.success('Address deleted')
  await reload()
  keepFocus()
}
</script>

<template>
  <ErrorNote :message="loadError" />
  <EmptyState v-if="hooks && !hooks.length" title="No addresses yet" description="Hoursettle can tell another program when something happens, such as an invoice being paid." />
  <Card v-else-if="hooks" class="gap-0 py-1">
    <CardContent>
      <Table>
        <TableHeader><TableRow><TableHead>Address</TableHead><TableHead class="max-md:hidden">Told about</TableHead><TableHead>Latest</TableHead><TableHead><span class="sr-only">Open</span></TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="h in hooks" :key="h.id" :class="{ 'bg-muted/50': h.id === openId }">
            <TableCell class="align-top wrap-anywhere whitespace-normal"><span class="font-medium">{{ h.url }}</span><p class="text-xs text-muted-foreground md:hidden">{{ about(h) }}</p></TableCell>
            <TableCell class="align-top whitespace-normal max-md:hidden">{{ about(h) }}</TableCell>
            <TableCell class="align-top whitespace-normal">
              <Badge v-if="!h.enabled" variant="outline">Off</Badge>
              <Badge v-else-if="h.problem" variant="destructive">Not accepted</Badge>
              <Badge v-else-if="h.lastAt" variant="secondary">Accepted</Badge>
              <span v-else class="text-muted-foreground">Nothing yet</span>
              <p v-if="h.lastAt" class="text-xs text-muted-foreground">{{ capital(moment(h.lastAt)) }}</p>
            </TableCell>
            <TableCell class="text-right align-top"><Button variant="outline" size="sm" :aria-expanded="h.id === openId" :aria-label="`${h.id === openId ? 'Close' : 'Open'} ${h.url}`" @click="toggleOpen(h.id)">{{ h.id === openId ? 'Close' : 'Open' }}</Button></TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </CardContent>
  </Card>

  <section v-if="opened" ref="messages" tabindex="-1" aria-label="Messages" class="mt-3 scroll-my-3 outline-none">
  <Card>
    <CardHeader><CardTitle>Messages in the last 30 days</CardTitle><CardDescription class="wrap-anywhere">{{ opened.url }}</CardDescription></CardHeader>
    <CardContent>
      <WebhookMessages :key="opened.id" :hook="opened" @tried="reload">
        <Button variant="outline" size="sm" @click="editing = opened">Edit</Button>
        <Button variant="outline" size="sm" @click="replacing = true">New secret</Button>
        <Button variant="outline" size="sm" @click="deleting = true">Delete</Button>
      </WebhookMessages>
    </CardContent>
  </Card>
  </section>

  <AppDialog v-model:open="dialog" :title="editing ? 'Edit this address' : 'Add an address'">
    <form class="space-y-4" @submit.prevent="save">
      <TextField v-model="form.url" label="Address" type="url" placeholder="https://example.com/hoursettle" hint="It must start with https:// and be on the public internet." maxlength="500" autocomplete="off" spellcheck="false" required />
      <fieldset class="text-sm">
        <legend class="mb-1.5 font-medium">Tell it about</legend>
        <div class="grid grid-cols-2 gap-x-4 gap-y-3">
          <div v-for="[name, events] in groups" :key="name" role="group" :aria-label="name" class="space-y-1.5">
            <p class="text-xs text-muted-foreground">{{ name }}</p>
            <label v-for="e in events" :key="e" class="flex items-center gap-2"><Checkbox :model-value="form.events.includes(e)" @update:model-value="toggle(e, !!$event)" />{{ eventNames[e] }}</label>
          </div>
        </div>
      </fieldset>
      <SwitchField v-if="editing" v-model="form.enabled" label="Send messages" hint="Turning this off drops anything still waiting." />
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="dialog = false">Cancel</Button>
        <Button :aria-disabled="busy">{{ editing ? 'Save changes' : 'Add address' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
  <AppDialog v-model:open="made.open" keep title="Signing secret" description="The receiver needs this to check that a message came from Hoursettle. Copy it now. It is not shown again.">
    <CopyField label="Secret" :value="made.secret" />
    <DialogFooter><Button @click="made.open = false">Done</Button></DialogFooter>
  </AppDialog>
  <ConfirmDialog v-model:open="replacing" title="Make a new secret?" description="Messages are signed with it from now on, so the receiver must have it too." confirm="Make a new secret" :action="replace" />
  <ConfirmDialog v-model:open="deleting" title="Delete this address?" :description="`${opened?.url} is told nothing more, and its list of messages goes too.`" confirm="Delete address" destructive :action="remove" />
</template>
