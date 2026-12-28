<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { api, keepFocus, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import LeaveGuard from '../components/LeaveGuard.vue'
import LogoField from '../components/LogoField.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import TextField from '../components/TextField.vue'
import type { Settings } from '../types'

const { data: form, error: loadError } = useLoad(() => api.get<Settings>('/settings'))
const percent = ref(0)
const saved = ref('')
const state = () => JSON.stringify([form.value, String(percent.value)])
watch(form, (now, before) => {
  if (!now || before) return
  percent.value = now.taxRateBasisPoints / 100
  saved.value = state()
})
const changed = computed(() => !!form.value && !!saved.value && state() !== saved.value)
const { busy, error, run } = useAction()
const save = async () => {
  if (busy.value) return
  const sent = state()
  const ok = await run(() =>
    api.put('/settings', {
      ...form.value,
      paymentDays: Number(form.value!.paymentDays),
      nextInvoice: Number(form.value!.nextInvoice),
      taxRateBasisPoints: Math.round(Number(percent.value) * 100),
    }),
  )
  keepFocus()
  // The button is at the top, so an error there may be out of sight.
  if (!ok) return void toast.error(error.value)
  saved.value = sent
  toast.success('Settings saved')
}
</script>

<template>
  <PageHeader title="Company" description="These appear on invoices. Invoices already issued keep the details they were issued with.">
    <Button v-if="form" form="company" :disabled="!changed" :aria-disabled="busy">Save changes</Button>
  </PageHeader>
  <LeaveGuard :changed="changed" />
  <ErrorNote :message="loadError || error" class="mb-3 max-w-4xl" />
  <PageLoading v-if="!form && !loadError" />
  <form v-if="form" id="company" class="max-w-4xl" @submit.prevent="save">
    <Card>
      <CardContent class="grid gap-x-8 gap-y-5 md:grid-cols-2">
        <section class="space-y-3.5">
          <CardHeader class="px-0"><CardTitle>Your company</CardTitle></CardHeader>
          <TextField v-model="form.companyName" label="Company name" maxlength="100" required />
          <TextField v-model="form.address" label="Address" multiline maxlength="500" />
          <TextField v-model="form.companyNumber" label="Company number" maxlength="40" />
          <LogoField />
        </section>
        <section class="space-y-3.5">
          <CardHeader class="px-0"><CardTitle>Invoices</CardTitle></CardHeader>
          <TextField v-model="form.paymentDetails" label="Payment details" hint="Such as your bank account." multiline maxlength="1000" />
          <div class="grid items-start gap-4 sm:grid-cols-2">
            <TextField v-model="form.nextInvoice" label="Next invoice number" hint="To carry on from another system." type="number" min="1" max="99999999" required />
            <TextField v-model="form.paymentDays" label="Days to pay" hint="A client can have their own." type="number" min="0" max="365" required />
          </div>
        </section>
        <section class="space-y-3.5 md:col-span-2">
          <CardHeader class="px-0"><CardTitle>Tax</CardTitle></CardHeader>
          <div class="grid items-start gap-4 sm:grid-cols-3">
            <TextField v-model="form.taxLabel" label="Tax name" maxlength="20" required />
            <TextField v-model="percent" label="Tax rate (%)" hint="0 if you do not charge any." type="number" min="0" max="100" step="0.01" required />
            <TextField v-model="form.taxNumber" :label="`${form.taxLabel || 'Tax'} number`" maxlength="40" />
          </div>
          <p v-if="Number(percent) && !form.taxNumber.trim()" class="text-xs text-over-text">Invoices that charge {{ form.taxLabel || 'tax' }} usually have to show your {{ form.taxLabel || 'tax' }} number.</p>
        </section>
      </CardContent>
    </Card>
  </form>
</template>
