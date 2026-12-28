<script setup lang="ts">
import { DownloadIcon, FileUpIcon } from '@lucide/vue'
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, keepFocus, useAction, useLoad } from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DatePicker from '../components/DatePicker.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import PageHeader from '../components/PageHeader.vue'
import SwitchField from '../components/SwitchField.vue'
import { countOf, importBrief, importSpan, importSummary } from '../connections'
import { longMonth, moment, today, words } from '../format'
import { can } from '../session'
import { features, loadTodo } from '../time'
import type { ImportKind, ImportPreview, ImportRecord } from '../types'

const kinds: Record<ImportKind, { label: string; columns: string; more: string }> = {
  clients: { label: 'Clients', columns: 'Name', more: 'Contact, Email, Address, Reference, Days to pay and Email for invoices' },
  projects: { label: 'Projects', columns: 'Client and Project', more: 'Agreement and People' },
  time: { label: 'Time', columns: 'Date, Person, Client, Project, Hours and Description', more: 'Billable' },
}
const biggest = 5 * 1024 * 1024

const kind = ref<ImportKind>(useRoute().query.kind === 'time' ? 'time' : 'clients')
/** Read once, so that changing the file on disk cannot change what is saved. */
const file = ref<{ name: string; body: Blob }>()
const options = reactive({ notBillable: false, billedTo: '', addPeople: false })
const preview = ref<ImportPreview>()
const show = ref<'new' | 'there'>('new')
const { busy, error, run } = useAction()
const saving = useAction()

const path = (what: string, more: Record<string, string> = {}) =>
  `/imports/${kind.value}${what}?${new URLSearchParams({
    file: file.value!.name, ...(options.notBillable && { notBillable: 'true' }), ...(options.addPeople && { addPeople: 'true' }),
    ...(options.billedTo && { billedTo: options.billedTo }), ...more,
  })}`

/** What old time that is billable would do. */
const oldTime = computed(() => {
  const all = preview.value?.willBill ?? []
  const boxes: [string, string, typeof all][] = [
    ['Some hours will not count yet', 'They are from months that were invoiced elsewhere, which are closed. To count them, reopen every closed month from the latest back to the first one invoiced here. You can do that after saving this.', preview.value?.tooLate ?? []],
    ['Some hours are for projects without an agreement', 'They count towards nothing yet. Once a project has an agreement, they count if they are from before the first month to invoice here.', preview.value?.without ?? []],
    ['Some of this will be billed', 'It is billable, and from months that have finished but are not closed. If it has been billed already, say so above.', all.filter((b) => !b.prepaid)],
    ['Some of this uses up prepaid hours', 'It is billable, and from months that have finished. It comes off what they have bought, whichever day you choose above.', all.filter((b) => b.prepaid)],
  ]
  return boxes.filter(([, , list]) => list.length)
})

let latest = 0
/** Shows what would happen. If asked again meanwhile, only the last answer counts. */
async function look() {
  const mine = ++latest
  saving.error.value = error.value = ''
  busy.value = false
  await run(async () => {
    const p = await api.post<ImportPreview>(path(''), file.value!.body)
    if (mine !== latest) return
    preview.value = p
    show.value = p.new || !p.existing ? 'new' : 'there'
  })
}
watch(options, () => file.value && look())

function clear() {
  latest++
  file.value = preview.value = undefined
  error.value = saving.error.value = ''
  Object.assign(options, { notBillable: false, billedTo: '', addPeople: false })
}
watch(kind, clear)

const input = useTemplateRef<HTMLInputElement>('input')
async function choose(chosen?: File | null) {
  if (input.value) input.value.value = '' // so that choosing the same file again still counts
  if (!chosen) return
  clear()
  if (chosen.size > biggest) return void (error.value = 'That file is larger than 5 MB. Split it into several.')
  try {
    file.value = { name: chosen.name, body: new Blob([await chosen.arrayBuffer()]) }
  } catch {
    return void (error.value = 'That file could not be read. Close it in other programs, then try again.')
  }
  await look()
  if (!preview.value) file.value = undefined
  keepFocus()
}
const over = ref(false)
const drop = (e: DragEvent) => {
  over.value = false
  void choose(e.dataTransfer?.files[0])
}

const { data: imports, error: loadError, reload } = useLoad(() => api.get<ImportRecord[]>('/imports'))
const ready = computed(() => !!preview.value && !preview.value.wrong && !!preview.value.new)
const save = async () => {
  if (!ready.value || busy.value) return
  const done = await saving.run(async () => {
    const p = await api.post<ImportPreview>(path('', { save: preview.value!.check }), file.value!.body)
    clear()
    toast.success(`${countOf(p.kind, p.new)} saved`)
    void loadTodo()
    await reload()
  })
  if (!done && file.value) {
    // Perhaps something has changed since. Show what would happen now.
    const why = saving.error.value
    await look()
    saving.error.value = why
  }
  keepFocus()
}

const getMissing = (what: 'clients' | 'projects') =>
  saving.run(async () => {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(await api.file(path('/missing.csv', { what }), file.value!.body))
    a.download = `missing-${what}.csv`
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 10_000)
  })

/** Whether something below would help with the problems. */
const choices = computed(() => !!preview.value && (!!preview.value.unbillable || (!!preview.value.canAdd && can('admin'))))
const most = 200 // of each sort are listed
const rows = computed(() => preview.value?.rows.filter((r) => r.existing === (show.value === 'there')) ?? [])
const total = computed(() => (show.value === 'new' ? preview.value?.new : preview.value?.existing) ?? 0)
/** A line of time for a phone, without what is empty. */
const brief = (cells: string[]) => [...cells.slice(0, 6), cells[6] === 'No' ? 'not billable' : ''].filter(Boolean).join(', ')

const undoing = ref<ImportRecord>()
const undo = async () => {
  await api.delete(`/imports/${undoing.value!.id}`)
  toast.success('Import undone')
  void loadTodo()
  await reload()
  keepFocus()
}
const capital = (s: string) => s[0]!.toUpperCase() + s.slice(1)
</script>

<template>
  <PageHeader title="Import" description="Bring in what you already have, in this order: clients, people, agreements, projects, then time.">
    <template v-if="preview">
      <Button variant="outline" @click="input?.click()"><span class="sm:hidden">Change file</span><span class="max-sm:hidden">Choose another file</span></Button>
      <Button :disabled="!ready" :aria-disabled="saving.busy.value || busy" @click="save">
        <template v-if="saving.busy.value">Saving</template><template v-else>Save<span v-if="preview.new"> <span class="max-sm:hidden">{{ countOf(kind, preview.new) }}</span><span class="sm:hidden">{{ preview.new.toLocaleString('en-GB') }}</span></span></template>
      </Button>
    </template>
  </PageHeader>
  <input ref="input" type="file" accept=".csv,.txt,.tsv,text/csv,text/plain" class="hidden" aria-label="CSV file" @change="choose(($event.target as HTMLInputElement).files?.[0])" />

  <p role="status" class="sr-only">{{ preview ? importSummary(preview) : '' }}</p>

  <!-- Changing it clears the file, so an arrow key only moves along. -->
  <Tabs v-model="kind" activation-mode="manual" class="mb-6 max-w-full overflow-x-auto">
    <TabsList><TabsTrigger v-for="(k, value) in kinds" :key="value" :value="value">{{ k.label }}</TabsTrigger></TabsList>
  </Tabs>
  <ErrorNote :message="error || saving.error.value" class="mb-3" />

  <template v-if="!preview">
    <div
      class="flex flex-col items-center gap-1.5 rounded-2xl border border-dashed border-input px-6 py-14 text-center transition-colors"
      :class="{ 'border-ring bg-muted/50': over }"
      @dragover.prevent="over = true" @dragleave="over = false" @drop.prevent="drop"
    >
      <p class="font-medium">Drop a CSV file here</p>
      <p class="max-w-prose text-sm text-muted-foreground">Saved from Excel or another program. Nothing is saved until you have seen what will happen.</p>
      <div class="mt-4 flex flex-wrap justify-center gap-2">
        <Button :aria-disabled="busy" @click="input?.click()"><FileUpIcon />{{ busy ? 'Reading' : 'Choose a file' }}</Button>
        <Button variant="outline" as-child><a :href="`/api/imports/${kind}/example.csv`" download><DownloadIcon />Download an example</a></Button>
      </div>
    </div>
    <p class="mt-3 text-sm text-muted-foreground">Columns: <span class="font-medium text-foreground">{{ kinds[kind].columns }}</span>. If you like, also {{ kinds[kind].more }}. They can be in any order.</p>
  </template>

  <div v-else class="space-y-10 transition-opacity" :class="{ 'opacity-60': busy }" :aria-busy="busy">
    <div class="rounded-xl bg-muted/70 px-4 py-3 text-sm">
      <p class="wrap-anywhere">
        <span class="font-medium">{{ preview.file }}:</span> {{ busy ? 'Checking it again.' : importSummary(preview) }}
        <span v-if="!busy" class="text-muted-foreground">{{ importSpan(preview) }}</span>
      </p>
      <p v-if="preview.toApprove">{{ preview.toApprove === 1 ? 'One of your own weeks needs' : `${preview.toApprove} of your own weeks need` }} approving after this, as the time in {{ preview.toApprove === 1 ? 'it' : 'them' }} changes.</p>
      <p v-if="preview.unused.length" class="wrap-anywhere text-muted-foreground">Not used: {{ preview.unused.join(', ') }}.</p>
    </div>

    <Card v-if="preview.problems.length">
      <CardHeader>
        <CardTitle>{{ preview.wrong === 1 ? 'One line has a problem' : `${preview.wrong.toLocaleString('en-GB')} lines have a problem` }}</CardTitle>
        <CardDescription>Nothing can be saved until these are put right. {{ choices ? 'Change the file, or see the choices below.' : 'Change the file, then choose it again.' }}</CardDescription>
      </CardHeader>
      <CardContent class="space-y-3">
        <ul class="divide-y">
          <li v-for="p in preview.problems" :key="p.message" class="grid gap-x-4 py-2 sm:grid-cols-[10rem_1fr]">
            <span class="wrap-anywhere text-muted-foreground">{{ p.where }}</span><span class="wrap-anywhere">{{ p.message }}</span>
          </li>
        </ul>
        <div v-if="preview.newClients.length || preview.newProjects.length" class="flex flex-wrap items-center gap-2">
          <Button v-if="preview.newClients.length" variant="outline" size="sm" :aria-disabled="saving.busy.value" @click="getMissing('clients')"><DownloadIcon />Missing clients ({{ preview.newClients.length }})</Button>
          <Button v-if="preview.newProjects.length" variant="outline" size="sm" :aria-disabled="saving.busy.value" @click="getMissing('projects')"><DownloadIcon />Missing projects ({{ preview.newProjects.length }})</Button>
          <p class="text-xs text-muted-foreground">Files to import first.</p>
        </div>
      </CardContent>
    </Card>

    <Card v-if="kind === 'time'">
      <CardHeader><CardTitle>How to save it</CardTitle></CardHeader>
      <CardContent class="space-y-4">
        <FormField v-slot="{ id, hintId }" label="Already billed up to" hint="Time up to this day is not charged again.">
          <DatePicker :id="id" v-model="options.billedTo" :max="today()" :aria-describedby="hintId" optional placeholder="None of it" class="sm:max-w-60" />
        </FormField>
        <SwitchField
          v-if="preview.unbillable || options.notBillable" v-model="options.notBillable" label="Keep time that can no longer be billed"
          :hint="`${preview.unbillable === 1 ? 'One line is' : `${preview.unbillable.toLocaleString('en-GB')} lines are`} from a closed month, or outside an agreement. ${preview.unbillable === 1 ? 'It is' : 'They are'} saved as not billable, so nobody is charged.`"
        />
        <SwitchField
          v-if="can('admin') && (preview.canAdd || options.addPeople)" v-model="options.addPeople" label="Add the people who are missing"
          :hint="options.addPeople && preview.newPeople.length ? `Adds ${preview.newPeople.join(', ')}. They cannot sign in unless you turn their accounts on.` : 'They are added as people who have left. They cannot sign in unless you turn their accounts on.'"
        />
        <div v-if="preview.willAsk.length" class="rounded-xl border px-4 py-3">
          <p class="font-medium">These agreements would still be invoiced for those months</p>
          <p class="text-muted-foreground">The fee, and any other time over, of a month that is not closed is still charged. If the whole month was invoiced already, set the first month to invoice here, before or after you save this. The hours then count towards the agreement.</p>
          <ul class="mt-1">
            <li v-for="b in preview.willAsk" :key="b.id" class="wrap-anywhere"><RouterLink :to="`/agreements/${b.id}?invoicing`" class="underline underline-offset-4">{{ b.agreement }}</RouterLink>: {{ b.from === b.to ? longMonth(b.from) : `${longMonth(b.from)} to ${longMonth(b.to)}` }}</li>
          </ul>
        </div>
        <div v-for="[title, about, list] in oldTime" :key="title" class="rounded-xl border px-4 py-3">
          <p class="font-medium">{{ title }}</p>
          <p class="text-muted-foreground">{{ about }}</p>
          <ul class="mt-1">
            <li v-for="b in list" :key="b.id" class="wrap-anywhere">{{ b.agreement }}: {{ words(b.minutes) }}, {{ b.from === b.to ? longMonth(b.from) : `${longMonth(b.from)} to ${longMonth(b.to)}` }}</li>
          </ul>
        </div>
      </CardContent>
    </Card>

    <Card v-if="preview.new || preview.existing">
      <CardHeader><CardTitle>{{ preview.wrong ? 'The other lines' : preview.new ? 'What will be saved' : 'Nothing new to save' }}</CardTitle><CardDescription v-if="kind !== 'time' && ready">This cannot be undone in one go. {{ kinds[kind].label }} can be changed or archived afterwards, but not deleted.</CardDescription></CardHeader>
      <CardContent>
        <Tabs v-model="show" class="mb-2 max-w-full overflow-x-auto">
          <TabsList><TabsTrigger value="new">New {{ preview.new.toLocaleString('en-GB') }}</TabsTrigger><TabsTrigger value="there">Already there {{ preview.existing.toLocaleString('en-GB') }}</TabsTrigger></TabsList>
        </Tabs>
        <Table v-if="rows.length">
          <TableHeader>
            <TableRow>
              <TableHead class="w-14">Line</TableHead><TableHead class="lg:hidden">What</TableHead>
              <TableHead v-for="(c, i) in preview.columns" :key="c" class="max-lg:hidden" :class="{ 'text-right': kind === 'time' && i === 4 }">{{ c }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="r in rows" :key="r.line">
              <TableCell class="align-top text-muted-foreground">{{ r.line }}</TableCell>
              <TableCell class="align-top wrap-anywhere whitespace-normal lg:hidden">
                <template v-if="kind === 'time'">{{ brief(r.cells) }}</template>
                <template v-for="b in kind === 'time' ? [] : [importBrief(kind, preview.columns, r.cells)]" :key="b.name"><p class="font-medium">{{ b.name }}</p><p v-for="part in b.rest" :key="part" class="text-xs text-muted-foreground">{{ part }}</p></template>
                <p v-if="r.note" class="text-xs text-muted-foreground">{{ r.note }}</p></TableCell>
              <TableCell v-for="(c, i) in r.cells" :key="i" class="max-w-72 align-top wrap-anywhere max-lg:hidden" :class="kind === 'time' && (i === 0 || i === 4) ? { 'whitespace-nowrap': true, 'text-right tabular-nums': i === 4 } : 'whitespace-normal'">
                {{ c }}<p v-if="r.note && i === (kind === 'time' ? 5 : 0)" class="text-xs text-muted-foreground">{{ r.note }}</p>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="text-muted-foreground">None.</p>
        <p v-if="total > most" class="mt-2 text-xs text-muted-foreground">The first {{ most }} of {{ total.toLocaleString('en-GB') }}.</p>
      </CardContent>
    </Card>
  </div>

  <ErrorNote :message="loadError" class="mt-3" />
  <Card v-if="imports?.length && !preview" class="mt-10 border-t pt-8">
    <CardHeader><CardTitle>Earlier imports</CardTitle></CardHeader>
    <CardContent>
      <Table>
        <TableHeader><TableRow><TableHead>File</TableHead><TableHead>Added</TableHead><TableHead class="max-sm:hidden">When</TableHead><TableHead class="max-md:hidden">By</TableHead><TableHead><span class="sr-only">Undo</span></TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="i in imports" :key="i.id">
            <TableCell class="align-top wrap-anywhere whitespace-normal"><span class="font-medium">{{ i.file }}</span><p class="text-xs text-muted-foreground sm:hidden">{{ capital(moment(i.at)) }}</p><p class="text-xs text-muted-foreground md:hidden">{{ i.by }}</p></TableCell>
            <TableCell class="align-top whitespace-normal">{{ countOf(i.kind, i.added) }}</TableCell>
            <TableCell class="align-top text-muted-foreground max-sm:hidden">{{ capital(moment(i.at)) }}</TableCell>
            <TableCell class="align-top text-muted-foreground max-md:hidden">{{ i.by }}</TableCell>
            <TableCell class="text-right align-top whitespace-normal">
              <span v-if="i.undoneAt" class="text-muted-foreground">Undone</span>
              <Button v-else-if="i.undo" variant="outline" size="sm" :aria-label="`Undo ${i.file}`" @click="undoing = i">Undo</Button>
              <span v-else-if="i.locked" class="text-xs text-muted-foreground">In a closed month</span>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </CardContent>
  </Card>
  <ConfirmDialog
    v-if="undoing" :open="true" title="Undo this import?" :description="`This deletes ${countOf('time', undoing.undo)} that came from ${undoing.file}, even if it has been changed since.${features.approval ? ' If some of it is yours, your weeks may need approving again.' : ''}`"
    confirm="Undo import" destructive :action="undo" @update:open="$event || (undoing = undefined)"
  />
</template>
