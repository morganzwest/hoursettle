<script setup lang="ts">
import { ArrowLeftIcon, PrinterIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { api, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceSheet from '../components/InvoiceSheet.vue'
import { invoiceNumber } from '../format'
import type { Invoice } from '../types'
import PortalLayout from './PortalLayout.vue'
import { portal } from './session'

const props = defineProps<{ id: string }>()
const { data: inv, error } = useLoad(() => api.get<Invoice>('/portal/invoices/' + props.id))
const print = () => window.print()
</script>

<template>
  <PortalLayout :title="inv ? `Invoice ${invoiceNumber(inv.number!)}` : 'Invoice'">
    <div class="mx-auto mb-3 flex max-w-3xl justify-between print:hidden">
      <Button variant="ghost" as-child><RouterLink to="/portal"><ArrowLeftIcon />Back</RouterLink></Button>
      <Button v-if="inv" @click="print"><PrinterIcon />Print or save PDF</Button>
    </div>
    <ErrorNote :message="error" class="mx-auto max-w-3xl" />
    <InvoiceSheet v-if="inv" :inv="inv" :logo="portal!.logo" portal />
  </PortalLayout>
</template>
