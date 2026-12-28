<script setup lang="ts">
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad } from '../api'
import ColourField from '../components/ColourField.vue'
import CopyField from '../components/CopyField.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LeaveGuard from '../components/LeaveGuard.vue'
import LogoField from '../components/LogoField.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import PortalViewForm from '../components/PortalViewForm.vue'
import SwitchField from '../components/SwitchField.vue'
import TextField from '../components/TextField.vue'
import type { PortalPanel } from '../types'

const wanted = ({ enabled, colour, welcome, view }: PortalPanel) => ({ enabled, colour, welcome, view })
const saved = ref('')
const { data: panel, error: loadError, reload } = useLoad(async () => {
  const p = await api.get<PortalPanel>('/portal-settings')
  saved.value = JSON.stringify(wanted(p))
  return p
})
const changed = computed(() => !!panel.value && JSON.stringify(wanted(panel.value)) !== saved.value)
const { busy, error, run } = useAction()
const save = async () => {
  if (busy.value) return
  if (await run(() => api.put('/portal-settings', wanted(panel.value!)))) {
    await reload()
    toast.success('Portal settings saved')
  } else toast.error(error.value)
  keepFocus()
}
const using = computed(() => panel.value!.clients.filter((c) => c.enabled).length)
const access = (c: PortalPanel['clients'][number]) => (!c.enabled ? 'Off' : !c.contacts ? 'On, nobody invited yet' : `On, ${c.contacts} ${c.contacts === 1 ? 'person' : 'people'}`)
</script>

<template>
  <PageHeader title="Client portal" description="Lets people at your clients sign in to see their own time and invoices.">
    <Button v-if="panel" form="portal" :disabled="!changed" :aria-disabled="busy">Save changes</Button>
  </PageHeader>
  <LeaveGuard :changed="changed" />
  <ErrorNote :message="loadError || error" class="mb-3" />
  <PageLoading v-if="!panel && !loadError" />
  <form v-if="panel" id="portal" class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-2" @submit.prevent="save">
    <div class="space-y-10">
      <Card>
        <CardContent class="space-y-4">
          <SwitchField v-model="panel.enabled" label="Client portal" hint="While this is off, no client can get in. You then choose which clients have it." />
          <CopyField label="Address for clients" :value="panel.url" />
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>How it looks</CardTitle></CardHeader>
        <CardContent class="space-y-5">
          <LogoField />
          <ColourField v-model="panel.colour" />
          <TextField v-model="panel.welcome" label="Welcome message" hint="Shown at the top. Leave it empty for none." multiline maxlength="1000" />
        </CardContent>
      </Card>
    </div>
    <Card>
      <CardHeader><CardTitle>What clients see</CardTitle><CardDescription>A client can have settings of its own instead.</CardDescription></CardHeader>
      <CardContent><PortalViewForm v-model="panel.view" /></CardContent>
    </Card>
    <Card class="border-t pt-8 lg:col-span-2">
      <CardHeader><CardTitle>Clients</CardTitle><CardDescription>{{ using }} of {{ panel.clients.length }} have the portal. Open one to turn it on and invite people.</CardDescription></CardHeader>
      <CardContent>
        <Table v-if="panel.clients.length">
          <TableHeader><TableRow><TableHead>Client</TableHead><TableHead>Portal</TableHead><TableHead class="max-sm:hidden">Sees</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="c in panel.clients" :key="c.id">
              <TableCell class="whitespace-normal"><RouterLink :to="`/clients/${c.id}?tab=portal`" class="font-medium hover:underline">{{ c.name }}</RouterLink></TableCell>
              <TableCell :class="{ 'text-muted-foreground': !c.enabled }">{{ access(c) }}</TableCell>
              <TableCell class="text-muted-foreground max-sm:hidden">{{ c.enabled ? (c.custom ? 'Its own settings' : 'The usual') : '' }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="text-muted-foreground">Add a client first.</p>
      </CardContent>
    </Card>
  </form>
</template>
