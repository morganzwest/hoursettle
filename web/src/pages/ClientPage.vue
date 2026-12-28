<script setup lang="ts">
import { ChevronDownIcon, PencilIcon, PlusIcon, XIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useAction, useLoad } from '../api'
import AgreementForm from '../components/AgreementForm.vue'
import AppDialog from '../components/AppDialog.vue'
import ClientAlerts from '../components/ClientAlerts.vue'
import ClientDialog from '../components/ClientDialog.vue'
import ClientFlags from '../components/ClientFlags.vue'
import ClientPortalTab from '../components/ClientPortalTab.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ForecastLine from '../components/ForecastLine.vue'
import HoursBar from '../components/HoursBar.vue'
import InvoiceTable from '../components/InvoiceTable.vue'
import MonthChart from '../components/MonthChart.vue'
import OwnerSelect from '../components/OwnerSelect.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import ProjectDialog from '../components/ProjectDialog.vue'
import { clock, describeKind, longDate, mediumDate, money, monthName, roughMoney, short, shortDate, today, words } from '../format'
import { can, teamKinds } from '../session'
import type { AlertState, ClientAgreement, ClientDetail, Project, Team } from '../types'

const props = defineProps<{ id: string }>()
const route = useRoute()
const router = useRouter()
const { data: c, error, reload } = useLoad(() => api.get<ClientDetail>('/clients/' + props.id))
const { data: teams } = useLoad(() => api.get<Team[]>('/teams'))
const billing = computed(() => can('billing'))

const tab = computed({
  get: () => String(route.query.tab ?? 'overview'),
  set: (t) => void router.replace({ query: t === 'overview' ? {} : { tab: t } }),
})

const agreementOf = (p: Project) => c.value!.agreementList.find((a) => a.id === p.agreementId)
/** Fixed prices are shown with their project, so only those without one are listed here. */
const agreements = computed(() => c.value?.agreementList.filter((a) => a.kind !== 'fixed' || !c.value!.projectList.some((p) => p.agreementId === a.id)) ?? [])
const current = computed(() => agreements.value.filter((a) => a.inForce))
const alertsOf = (a: ClientAgreement) => c.value!.alerts.filter((x) => x.agreementId === a.id)
const period = (a: ClientAgreement) => (a.end ? `${a.end < today() ? 'Ended' : 'Ends'} ${longDate(a.end)}` : a.start > today() ? `Starts ${longDate(a.start)}` : `Since ${longDate(a.start)}`)
const price = (a: ClientAgreement) =>
  a.kind === 'prepaid' ? '' : a.kind === 'fixed' ? money(a.fixedFeePence ?? 0) : a.monthlyFeePence ? `${money(a.monthlyFeePence)} a month` : `${money(a.overageRatePence ?? 0)} an hour`

/** What the hours are for, beside the name. */
const lasts = (a: ClientAgreement) =>
  a.balance?.last ? `To the end of ${monthName(a.balance.last)}` : describeKind(a) + (a.balance?.expires ? `, ${short(a.balance.expiringMinutes!)} to use by ${mediumDate(a.balance.expires)}` : '')
/** Why the client is not emailed about their hours, when they might be expected to be. */
const silent: Record<AlertState, string> = {
  on: '', off: '',
  paused: 'Emails to them about hours used are paused.',
  nowhere: 'They are not emailed about hours used, because they have no contact email.',
  hidden: 'They are not emailed about hours used, because their portal does not show them hours left in open months.',
}

const editing = ref(false)
const agreeing = ref(false)
const project = ref<Project>()
const projecting = ref(false)
function openProject(p?: Project) {
  project.value = p
  projecting.value = true
}

const details = computed(() =>
  [
    c.value!.contactName, c.value!.contactEmail, c.value!.reference && `Reference ${c.value!.reference}`,
    c.value!.paymentDays !== null && c.value!.invoices && `${c.value!.paymentDays} days to pay`,
  ].filter(Boolean).join(' · ') || 'No contact yet',
)
const { run, error: teamError } = useAction()
async function change(action: () => Promise<unknown>) {
  if (await run(action)) await reload()
  else toast.error(teamError.value)
}
const unassigned = computed(() => teams.value?.filter((t) => !c.value?.teams.some((a) => a.teamId === t.id)) ?? [])
const assign = (t: Team) => change(() => api.put(`/clients/${props.id}/teams/${t.id}`, { ownerId: null }))
const unassign = (id: number) => change(() => api.delete(`/clients/${props.id}/teams/${id}`))
</script>

<template>
  <PageHeader :title="c?.name ?? 'Client'" :trail="[['/clients', 'Clients']]">
    <template v-if="c" #badges><Badge v-if="!c.active" variant="secondary">Archived</Badge><ClientFlags :flags="c.flags" class="max-sm:hidden" /></template>
    <template v-if="c" #default>
      <template v-if="billing">
        <Button variant="outline" @click="editing = true"><PencilIcon />Edit</Button>
        <DropdownMenu v-if="c.active">
          <DropdownMenuTrigger as-child><Button><PlusIcon />Add<ChevronDownIcon /></Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end" class="w-64">
            <DropdownMenuItem class="flex-col items-start gap-0" @select="agreeing = true">
              Agreement<span class="text-xs text-muted-foreground">Agreed or prepaid hours, a monthly fee or an hourly rate</span>
            </DropdownMenuItem>
            <DropdownMenuItem class="flex-col items-start gap-0" @select="openProject()">
              Project<span class="text-xs text-muted-foreground">Work under an agreement, or at a fixed price</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </template>
    </template>
  </PageHeader>
  <ErrorNote :message="error" />
  <PageLoading v-if="!c && !error" />
  <template v-if="c">
    <!-- Moving between tabs with the arrow keys does not open them, as one can ask about changes first. -->
    <Tabs v-model="tab" activation-mode="manual">
      <div class="flex max-w-full flex-wrap items-center justify-between gap-x-6 gap-y-2">
        <div class="max-w-full overflow-x-auto"><TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="agreements">Agreements {{ agreements.length }}</TabsTrigger>
          <TabsTrigger value="projects">Projects {{ c.projectList.length }}</TabsTrigger>
          <TabsTrigger v-if="c.invoices" value="invoices">Invoices {{ c.invoices.length }}</TabsTrigger>
          <TabsTrigger v-if="billing" value="portal">Portal</TabsTrigger>
        </TabsList></div>
        <p class="min-w-0 text-sm wrap-anywhere text-muted-foreground">{{ details }}</p>
      </div>

      <TabsContent value="overview" class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-3">
        <div class="space-y-10 lg:col-span-2">
          <Card>
            <CardHeader><CardTitle>Hours now</CardTitle></CardHeader>
            <CardContent>
              <ul v-if="current.length" class="space-y-6">
                <li v-for="a in current" :key="a.id">
                  <p class="flex flex-wrap justify-between gap-x-3">
                    <span class="font-medium wrap-anywhere">{{ a.name }}</span>
                    <span class="text-muted-foreground">{{ lasts(a) }}</span>
                  </p>
                  <template v-if="a.balance">
                    <HoursBar :used="a.balance.usedMinutes" :allowed="a.balance.allowedMinutes" :extra="a.balance.extraMinutes" />
                    <ForecastLine v-if="a.balance.forecast" :of="a.balance.forecast" />
                    <p v-if="a.balance.expiredMinutes" class="mt-1 text-xs text-muted-foreground">{{ words(a.balance.expiredMinutes) }} expired unused.</p>
                  </template>
                  <div v-if="alertsOf(a).length" class="mt-2"><ClientAlerts :alerts="alertsOf(a)" @changed="reload" /></div>
                </li>
              </ul>
              <p v-else class="text-muted-foreground">No agreement is in force.</p>
              <p v-if="silent[c.alertState] && current.some((a) => a.balance)" class="mt-3 text-xs text-muted-foreground">{{ silent[c.alertState] }}</p>
            </CardContent>
          </Card>
          <div class="grid gap-x-12 gap-y-10" :class="{ 'sm:grid-cols-2': c.monthlyValuePence !== undefined }">
            <Card>
              <CardHeader><CardTitle>Hours worked</CardTitle></CardHeader>
              <CardContent><MonthChart label="Hours worked each month" :points="c.months.map((m) => ({ month: m.month, value: m.usedMinutes }))" :format="short" /></CardContent>
            </Card>
            <Card v-if="c.monthlyValuePence !== undefined">
              <CardHeader><CardTitle>Billed</CardTitle></CardHeader>
              <CardContent><MonthChart label="Billed each month" :points="c.months.map((m) => ({ month: m.month, value: m.billedPence! }))" :format="roughMoney" /></CardContent>
            </Card>
          </div>
        </div>
        <div class="space-y-10">
          <Card>
            <CardHeader>
              <CardTitle class="self-center">Looked after by</CardTitle>
              <CardAction v-if="billing && unassigned.length">
                <DropdownMenu>
                  <DropdownMenuTrigger as-child><Button variant="outline" size="sm"><PlusIcon />Team</Button></DropdownMenuTrigger>
                  <DropdownMenuContent align="end" class="w-48"><DropdownMenuItem v-for="t in unassigned" :key="t.id" @select="assign(t)">{{ t.name }}</DropdownMenuItem></DropdownMenuContent>
                </DropdownMenu>
              </CardAction>
            </CardHeader>
            <CardContent>
              <ul v-if="c.teams.length" class="space-y-2">
                <li v-for="t in c.teams" :key="t.teamId" class="flex items-center gap-2">
                  <div class="min-w-0 flex-1">
                    <p class="font-medium">{{ t.name }}</p>
                    <p v-if="teamKinds[t.kind].toLowerCase() !== t.name.toLowerCase()" class="text-xs text-muted-foreground">{{ teamKinds[t.kind] }}</p>
                  </div>
                  <OwnerSelect :client="c" :assigned="t" :team="teams?.find((x) => x.id === t.teamId)" class="w-41" @changed="reload" />
                  <Button v-if="billing" variant="ghost" size="icon-sm" :aria-label="`Take ${c.name} away from ${t.name}`" @click="unassign(t.teamId)"><XIcon /></Button>
                </li>
              </ul>
              <p v-else class="text-muted-foreground">No team yet.{{ billing && !unassigned.length ? ' Create one on the Teams page.' : '' }}</p>
            </CardContent>
          </Card>
          <Card>
            <CardHeader><CardTitle>Latest work</CardTitle></CardHeader>
            <CardContent>
              <ul v-if="c.work.length" class="space-y-3.5">
                <li v-for="w in c.work" :key="w.id" class="flex justify-between gap-3">
                  <div class="min-w-0"><p class="truncate">{{ w.description }}</p><p class="truncate text-xs text-muted-foreground">{{ w.userName }}, {{ w.projectName }}</p></div>
                  <div class="text-right whitespace-nowrap"><p>{{ clock(w.minutes) }}</p><p class="text-xs text-muted-foreground">{{ shortDate(w.workedOn) }}</p></div>
                </li>
              </ul>
              <p v-else class="text-muted-foreground">Nothing logged yet.</p>
            </CardContent>
          </Card>
        </div>
      </TabsContent>

      <TabsContent value="agreements">
        <EmptyState v-if="!agreements.length" title="No agreements yet" description="An agreement is what you have agreed with them: hours each month, a fee, or an hourly rate.">
          <Button v-if="billing" @click="agreeing = true"><PlusIcon />Add agreement</Button>
        </EmptyState>
        <div v-else class="grid gap-5 md:grid-cols-2 2xl:grid-cols-3">
          <Card v-for="a in agreements" :key="a.id" boxed :class="{ 'opacity-60': !a.inForce }">
            <CardHeader>
              <CardTitle class="wrap-anywhere">{{ a.name }}</CardTitle>
              <CardDescription>{{ describeKind(a) }}</CardDescription>
              <CardAction v-if="c.monthlyValuePence !== undefined"><Button variant="outline" size="sm" as-child><RouterLink :to="`/agreements/${a.id}`" :aria-label="`Open ${a.name}`">Open</RouterLink></Button></CardAction>
            </CardHeader>
            <CardContent class="mt-auto space-y-2">
              <HoursBar v-if="a.balance" :used="a.balance.usedMinutes" :allowed="a.balance.allowedMinutes" :extra="a.balance.extraMinutes" />
              <p class="flex justify-between text-muted-foreground"><span>{{ period(a) }}</span><span v-if="a.overageRatePence !== undefined" class="text-foreground">{{ price(a) }}</span></p>
            </CardContent>
          </Card>
        </div>
      </TabsContent>

      <TabsContent value="projects">
        <EmptyState v-if="!c.projectList.length" title="No projects yet" description="A project is what people log time to. It can come under an agreement, or have a price of its own.">
          <Button v-if="billing" @click="openProject()"><PlusIcon />Add project</Button>
        </EmptyState>
        <Card v-else>
          <CardContent>
            <Table>
              <TableHeader><TableRow><TableHead>Project</TableHead><TableHead>Billing</TableHead><TableHead class="max-sm:hidden">Progress</TableHead><TableHead><span class="sr-only">Actions</span></TableHead></TableRow></TableHeader>
              <TableBody>
                <TableRow v-for="p in c.projectList" :key="p.id" :class="{ 'opacity-60': !p.active }">
                  <TableCell><span class="font-medium">{{ p.name }}</span><Badge v-if="!p.active" variant="secondary" class="ml-2">Archived</Badge></TableCell>
                  <TableCell class="whitespace-normal">
                    <template v-if="agreementOf(p)?.kind === 'fixed'">Fixed price{{ agreementOf(p)!.fixedFeePence == null ? '' : `, ${money(agreementOf(p)!.fixedFeePence!)}` }}</template>
                    <template v-else>{{ p.agreementName || 'Not billable' }}</template>
                  </TableCell>
                  <TableCell class="w-56 max-sm:hidden"><HoursBar v-if="agreementOf(p)?.kind === 'fixed' && agreementOf(p)!.balance" :used="agreementOf(p)!.balance!.usedMinutes" :allowed="agreementOf(p)!.balance!.allowedMinutes" compact /></TableCell>
                  <TableCell class="text-right">
                    <Button v-if="agreementOf(p)?.kind === 'fixed' && c.monthlyValuePence !== undefined" variant="ghost" size="xs" as-child><RouterLink :to="`/agreements/${p.agreementId}`">Price</RouterLink></Button>
                    <Button v-if="billing" variant="ghost" size="xs" :aria-label="`Edit ${p.name}`" @click="openProject(p)">Edit</Button>
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </TabsContent>

      <TabsContent v-if="c.invoices" value="invoices">
        <EmptyState v-if="!c.invoices.length" title="No invoices yet" description="Closing a month drafts its invoice." />
        <InvoiceTable v-else :invoices="c.invoices" />
      </TabsContent>
      <TabsContent v-if="billing" value="portal"><ClientPortalTab :client="c" /></TabsContent>
    </Tabs>

    <template v-if="billing">
      <ClientDialog v-model:open="editing" :client="c" @saved="reload" />
      <ProjectDialog v-if="projecting" v-model:open="projecting" :project="project" :client-id="c.id" @saved="((tab = 'projects'), reload())" />
      <AppDialog v-model:open="agreeing" :title="`Add an agreement for ${c.name}`" wide>
        <AgreementForm :client="c" @saved="(id) => router.push(`/agreements/${id}`)" @cancel="agreeing = false" />
      </AppDialog>
    </template>
  </template>
</template>
