<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction, useLoad } from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceSheet from '../components/InvoiceSheet.vue'
import PageHeader from '../components/PageHeader.vue'
import { invoiceNumber } from '../format'
import { can, session } from '../session'
import type { Invoice, InvoiceStatus as Status } from '../types'

const props = defineProps<{ id: string }>()
const path = '/invoices/' + props.id
const { data: inv, error: loadError, reload } = useLoad(() => api.get<Invoice>(path))
const title = computed(() => (inv.value?.number ? `Invoice ${invoiceNumber(inv.value.number)}` : inv.value ? 'Draft invoice' : 'Invoice'))
/** Not everyone who can open an invoice can see the list of them. */
const trail: [string, string][] = can('billing') ? [['/invoices', 'Invoices']] : [['/clients', 'Clients']]

const { busy, error, run } = useAction()
const voiding = ref(false)
const issue = () => run(async () => { await api.post(path + '/issue'); await reload() })
const change = async (status: Status) => {
  await api.put(path + '/status', { status })
  await reload()
}
const mark = (status: Status) => run(() => change(status))
const print = () => window.print()
</script>

<template>
  <!-- Browsers offer the name of the tab when saving a PDF. -->
  <PageHeader :title="title" :trail="trail" :tab="inv ? `${title}, ${inv.buyerName}` : undefined">
    <template v-if="inv">
      <Button v-if="inv.status !== 'draft'" variant="outline" @click="print">Print or save PDF</Button>
      <template v-if="can('billing')">
        <Button v-if="inv.status === 'draft'" :disabled="busy" @click="issue">Issue invoice</Button>
        <Button v-if="inv.status === 'issued'" variant="outline" @click="voiding = true">Void</Button>
        <Button v-if="inv.status === 'paid'" variant="outline" :disabled="busy" @click="mark('issued')">Mark as unpaid</Button>
        <Button v-if="inv.status === 'issued'" :disabled="busy" @click="mark('paid')">Mark as paid</Button>
      </template>
    </template>
  </PageHeader>
  <ErrorNote :message="loadError || error" class="mx-auto mb-3 max-w-3xl print:hidden" />
  <template v-if="inv">
    <p v-if="inv.status === 'draft' && can('billing')" class="mx-auto mb-3 max-w-3xl text-sm text-muted-foreground print:hidden">
      Issuing gives it a number and today's date. To change the hours, <RouterLink :to="`/agreements/${inv.agreementId}`" class="underline underline-offset-4">reopen the month</RouterLink>.
    </p>

    <InvoiceSheet :inv="inv" :logo="session?.logo" />
    <ConfirmDialog v-model:open="voiding" :title="`Void invoice ${invoiceNumber(inv.number ?? 0)}?`" description="This cannot be undone. The number stays used." confirm="Void invoice" destructive :action="() => change('void')" />
  </template>
</template>
