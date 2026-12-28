<script setup lang="ts">
import { BookmarkIcon, ChevronDownIcon, PlusIcon, Trash2Icon } from '@lucide/vue'
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { api, useAction, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import SwitchField from '../components/SwitchField.vue'
import TextField from '../components/TextField.vue'
import { can } from '../session'
import type { SavedReport } from '../types'

const props = defineProps<{ query: string }>()
const router = useRouter()
const { data: reports, reload } = useLoad(() => api.get<SavedReport[]>('/reports/saved'))
const open = (r: SavedReport) => router.push({ path: '/reports', query: Object.fromEntries(new URLSearchParams(r.query)) })
const current = computed(() => reports.value?.find((r) => r.query === props.query))

const saving = ref(false)
const form = reactive({ name: '', shared: false })
const { busy, error, run } = useAction()
function start() {
  Object.assign(form, { name: current.value?.mine ? current.value.name : '', shared: current.value?.mine ? current.value.shared : false })
  error.value = ''
  saving.value = true
}
const save = () =>
  run(async () => {
    await api.post('/reports/saved', { ...form, query: props.query })
    await reload()
    saving.value = false
    toast.success('Report saved')
  })
const doomed = ref<SavedReport>()
const removing = ref(false)
const remove = async () => {
  await api.delete(`/reports/saved/${doomed.value!.id}`)
  await reload()
}
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child><Button variant="outline"><BookmarkIcon /><span class="max-w-40 truncate">{{ current?.name ?? 'Saved reports' }}</span><ChevronDownIcon /></Button></DropdownMenuTrigger>
    <DropdownMenuContent align="end" class="w-72">
      <DropdownMenuLabel v-if="!reports?.length" class="font-normal text-muted-foreground">Save the dates and choices you use often, and open them again here.</DropdownMenuLabel>
      <div v-for="r in reports" :key="r.id" class="flex items-center">
        <DropdownMenuItem class="min-w-0 flex-1 flex-col items-start gap-0" @select="open(r)"><span class="w-full truncate">{{ r.name }}</span><span v-if="r.shared" class="text-xs text-muted-foreground">{{ r.mine ? 'Shared by you' : `Shared by ${r.owner}` }}</span></DropdownMenuItem>
        <DropdownMenuItem v-if="r.mine || can('admin')" class="shrink-0" :aria-label="`Delete ${r.name}`" @select="((doomed = r), (removing = true))"><Trash2Icon /></DropdownMenuItem>
      </div>
      <DropdownMenuSeparator />
      <DropdownMenuItem @select="start"><PlusIcon />Save this report</DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>

  <AppDialog v-model:open="saving" title="Save this report" description="Keeps the dates, choices and export settings. A range such as last month moves on by itself.">
    <form class="space-y-4" @submit.prevent="save">
      <TextField v-model="form.name" label="Name" hint="Using the name of one of your own replaces it." maxlength="80" required autofocus />
      <SwitchField v-model="form.shared" label="Share it" hint="With everyone who can see reports." />
      <ErrorNote :message="error" />
      <DialogFooter><Button type="button" variant="outline" @click="saving = false">Cancel</Button><Button :disabled="busy">Save report</Button></DialogFooter>
    </form>
  </AppDialog>
  <ConfirmDialog v-model:open="removing" :title="`Delete ${doomed?.name}?`" :description="doomed?.shared ? 'It goes for everyone it is shared with. No time or invoices are touched.' : 'No time or invoices are touched.'" confirm="Delete" destructive :action="remove" />
</template>
