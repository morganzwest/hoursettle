<script setup lang="ts">
import { computed, useId } from 'vue'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { api, useAction } from '../api'
import { hasPortalSwitch } from '../invoices'
import type { Invoice, InvoiceEmails } from '../types'
import ErrorNote from './ErrorNote.vue'

// Whether the client can see an invoice in the portal.
const props = defineProps<{ invoice: Invoice; emails?: InvoiceEmails | null }>()
const emit = defineEmits<{ changed: [] }>()
const id = useId()
const { busy, error, run } = useAction()

const what = computed(() => {
  const { status, inPortal, portalOpen, buyerName } = props.invoice
  if (inPortal) {
    if (!portalOpen) return `${buyerName} cannot see invoices in the portal at present.`
    return status === 'draft' ? `${buyerName} will see it once it is issued.` : `${buyerName} can see it.`
  }
  if (status === 'draft') return `${buyerName} will not see it there.`
  const emailed = portalOpen && props.emails?.history.some((e) => e.status === 'sent' && !e.copy)
  const reminders = props.emails?.reminder?.state === 'next'
  return `${buyerName} cannot see it.${reminders ? ' Reminders still go.' : ''}${emailed ? ' Any link to it in an email no longer works.' : ''}`
})
const set = (inPortal: boolean) => run(async () => { await api.put(`/invoices/${props.invoice.id}/options`, { inPortal }) }).then(() => emit('changed'))
</script>

<template>
  <div v-if="hasPortalSwitch(invoice)">
    <div class="flex items-center justify-between gap-4">
      <p><Label :for="id" class="mr-1.5 inline">Show in portal</Label><span :id="`${id}-hint`" class="text-muted-foreground">{{ what }}</span></p>
      <Switch :id="id" :aria-describedby="`${id}-hint`" :model-value="invoice.inPortal" :aria-disabled="busy" @update:model-value="set" />
    </div>
    <ErrorNote :message="error" class="mt-1.5" />
  </div>
</template>
