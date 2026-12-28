<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { api, keepFocus, useAction } from '../api'
import AppDialog from '../components/AppDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import { extra, longDate, money, monthName, period, words } from '../format'
import type { PortalHome, PortalRequest } from '../types'

// What the company is asking for now. Staff who look at the portal cannot answer.
const props = defineProps<{ home: PortalHome; preview?: boolean; refresh: () => Promise<void> }>()
const waiting = computed(() => props.home.requests?.filter((r) => r.status === 'waiting') ?? [])
const company = computed(() => props.home.companyName || 'We')
const tax = computed(() => (props.home.taxLabel ? `, plus ${props.home.taxLabel}` : ''))
const agreed = (r: PortalRequest) => words(r.includedMinutes) + (r.beforeMinutes ? ` included and the ${extra(r.beforeMinutes)} agreed already` : ' included')

const chosen = ref<PortalRequest | null>(null)
const open = ref(false)
const agreeing = ref(false)
const note = ref('')
const { busy, error, run } = useAction()
function choose(r: PortalRequest, agree: boolean) {
  chosen.value = r
  agreeing.value = agree
  note.value = error.value = ''
  open.value = true
}
async function answer() {
  // If a colleague was first, the message says so, and the page behind it is out of date.
  if (await run(() => api.post(`/portal/extra/${chosen.value!.id}`, { agree: agreeing.value, note: note.value }))) {
    open.value = false
    toast.success(`You ${agreeing.value ? 'agreed to' : 'declined'} ${extra(chosen.value!.minutes)}. ${props.home.companyName || 'The people you work with'} can see it.`)
  }
  await props.refresh()
  if (!open.value) keepFocus()
}
/** A colleague was first, or it was withdrawn, so there is nothing left to answer. */
const gone = computed(() => !!error.value && !waiting.value.some((r) => r.id === chosen.value?.id))
watch(open, (on) => on || !gone.value || keepFocus())
</script>

<template>
  <Card v-for="r in waiting" :key="r.id" boxed class="ring-primary/40">
    <CardHeader>
      <CardTitle class="text-base">{{ company }} asks for {{ extra(r.minutes) }}</CardTitle>
      <CardDescription>{{ r.agreementName }}, {{ period(r.first, r.last) }}. Asked by {{ r.askedBy }}, {{ longDate(r.askedAt.slice(0, 10)) }}.</CardDescription>
    </CardHeader>
    <CardContent class="space-y-2">
      <p class="max-w-prose whitespace-pre-line wrap-anywhere">{{ r.message }}</p>
      <p>Up to {{ words(r.minutes) }} after the {{ agreed(r) }}, at {{ money(r.ratePence) }} an hour. <span class="font-medium">At most {{ money(r.costPence) }}{{ tax }}.</span></p>
      <p class="max-w-prose text-muted-foreground">
        <template v-if="r.usedMinutes">{{ words(r.usedMinutes) }} used so far. </template>You pay only for hours that are still over at the end of {{ monthName(r.last) }}. Any beyond these are charged as your agreement says.
      </p>
      <div class="flex gap-2 pt-1 max-sm:grid max-sm:grid-cols-2">
        <Button variant="outline" :disabled="preview" :aria-label="`Decline ${extra(r.minutes)} for ${r.agreementName}`" @click="choose(r, false)">Decline</Button>
        <Button :disabled="preview" :aria-label="`Agree to ${extra(r.minutes)} for ${r.agreementName}`" @click="choose(r, true)">Agree</Button>
      </div>
    </CardContent>
  </Card>

  <AppDialog
    v-if="chosen"
    v-model:open="open"
    :title="`${agreeing ? 'Agree to' : 'Decline'} ${extra(chosen.minutes)}?`"
    :description="gone ? undefined : agreeing
      ? `Up to ${money(chosen.costPence)}${tax}, for ${chosen.agreementName}, ${period(chosen.first, chosen.last)}. Your name, email address and the time are kept with your answer.`
      : `This asks ${company === 'We' ? 'us' : company} not to do them. Hours already over can still be charged, as your agreement says.`"
  >
    <template v-if="gone">
      <ErrorNote :message="error" />
      <DialogFooter><Button @click="open = false">Close</Button></DialogFooter>
    </template>
    <form v-else class="space-y-4" @submit.prevent="answer">
      <TextField v-model="note" label="Note" hint="Optional." multiline maxlength="1000" />
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :aria-disabled="busy">{{ agreeing ? `Agree to ${words(chosen.minutes)}` : 'Decline' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
