<script setup lang="ts">
import { ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter } from '@/components/ui/card'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import TextField from '../components/TextField.vue'
import type { Settings } from '../types'

const { data: form, error: loadError } = useLoad(() => api.get<Settings>('/settings'))
const percent = ref(0)
watch(form, (now, before) => {
  if (now && !before) percent.value = now.taxRateBasisPoints / 100
})
const { busy, error, run } = useAction()
const save = async () => {
  const ok = await run(() =>
    api.put('/settings', { ...form.value, paymentDays: Number(form.value!.paymentDays), taxRateBasisPoints: Math.round(Number(percent.value) * 100) }),
  )
  if (ok) toast.success('Settings saved')
}
</script>

<template>
  <PageHeader title="Company" description="These appear on invoices. Invoices already issued keep the details they were issued with." />
  <ErrorNote :message="loadError" />
  <form v-if="form" class="max-w-2xl" @submit.prevent="save">
    <Card>
      <CardContent class="space-y-4">
        <TextField v-model="form.companyName" label="Company name" maxlength="100" required />
        <TextField v-model="form.address" label="Address" multiline maxlength="500" />
        <TextField v-model="form.paymentDetails" label="Payment details" hint="Such as your bank account." multiline maxlength="1000" />
        <div class="grid gap-4 sm:grid-cols-3">
          <TextField v-model="form.paymentDays" label="Days to pay" type="number" min="0" max="365" required />
          <TextField v-model="form.taxLabel" label="Tax name" maxlength="20" required />
          <TextField v-model="percent" label="Tax rate (%)" type="number" min="0" max="100" step="0.01" required />
        </div>
        <p class="text-xs text-muted-foreground">Leave the tax rate at 0 if you do not charge any.</p>
        <ErrorNote :message="error" />
      </CardContent>
      <CardFooter class="border-t"><Button :disabled="busy">Save settings</Button></CardFooter>
    </Card>
  </form>
</template>
