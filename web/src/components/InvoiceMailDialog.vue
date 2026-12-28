<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, ApiError, useAction } from '../api'
import { money } from '../format'
import { partLabel } from '../invoices'
import type { Invoice, InvoiceEmails } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

// Emails an invoice. For a draft, it issues it first.
const props = defineProps<{ invoice: Invoice; ready: InvoiceEmails }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: []; stale: [] }>()
const draft = computed(() => props.invoice.status === 'draft')

const form = reactive({ to: '', message: '' })
const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  Object.assign(form, { to: props.ready.to.join(', '), message: props.ready.message })
  error.value = ''
}, { immediate: true })

// If more joined a draft meanwhile, so does what is said of it, unless that was changed here.
watch(() => props.ready.message, (now, before) => {
  if (form.message === before) form.message = now
})

// The name in the greeting is only for the address it was written for.
const greeting = computed(() => props.ready.message.split('\n')[0]!)
watch(() => form.to, (to) => {
  const [first, ...rest] = form.message.split('\n')
  if (first !== greeting.value && first !== 'Hello,') return
  form.message = [to.trim() === props.ready.to.join(', ') ? greeting.value : 'Hello,', ...rest].join('\n')
})

const path = computed(() => `/invoices/${props.invoice.id}`)
const send = (mail: boolean) =>
  run(async () => {
    const email = { to: form.to.split(/[\s,;]+/).filter(Boolean), message: form.message }
    if (draft.value) {
      await api.post(path.value + '/issue', { revision: props.invoice.revision, email: mail ? email : undefined }).catch((e) => {
        if (e instanceof ApiError && e.status === 409) emit('stale')
        throw e
      })
    } else await api.post(path.value + '/email', email)
    open.value = false
    toast.success(!mail ? 'Invoice issued' : draft.value ? 'Invoice issued, and on its way' : 'Invoice on its way')
    emit('done')
  })
</script>

<template>
  <AppDialog v-model:open="open" :title="draft ? 'Issue invoice' : 'Email invoice'" :description="draft ? 'It gets a number and today\'s date. After that it cannot be changed.' : undefined">
    <form class="space-y-4" @submit.prevent="send(true)">
      <p v-if="draft" class="flex justify-between gap-4"><span class="min-w-0 wrap-anywhere"><span v-for="p in invoice.parts" :key="p.id" class="block">{{ partLabel(p) }}</span></span><span class="text-right"><span class="font-medium">{{ money(invoice.totalPence) }}</span>{{ invoice.taxRateBasisPoints ? ` with ${invoice.taxLabel}` : '' }}</span></p>
      <TextField v-model="form.to" label="To" hint="Separate more than one with commas." placeholder="accounts@example.com" autocomplete="off" required />
      <TextField v-model="form.message" label="Message" :hint="`The number, ${invoice.status === 'paid' || !invoice.totalPence ? 'total and the day it was paid' : 'amount and due date'} follow it, and the invoice is attached as a PDF.`" multiline rows="7" maxlength="2000" required />
      <p v-if="invoice.portalOn && !invoice.inPortal" class="text-muted-foreground">It is not shown in the portal, so the email has no link to it.</p>
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button v-if="draft" type="button" variant="outline" :aria-disabled="busy" @click="send(false)">Issue only</Button>
        <Button v-else type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :aria-disabled="busy">{{ draft ? 'Issue and email' : 'Send' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
