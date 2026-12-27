<script setup lang="ts">
import { ref, watch } from 'vue'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import type { Settings } from '../types'

const { data: form, error: loadError } = useLoad(() => api.get<Settings>('/settings'))
const percent = ref(0)
const saved = ref(false)
watch(form, (now, before) => {
  if (now && !before) percent.value = now.taxRateBasisPoints / 100
})
const { busy, error, run } = useAction()
const save = async () => {
  saved.value = false
  saved.value = await run(() => api.put('/settings', { ...form.value, taxRateBasisPoints: Math.round(percent.value * 100) }))
}
</script>

<template>
  <h1 class="mt-7 mb-4">Settings</h1>
  <ErrorNote :message="loadError" />
  <form v-if="form" class="sheet max-w-xl space-y-4 p-5" @submit.prevent="save" @input="saved = false">
    <p class="note">These appear on invoices. Invoices already issued keep the details they were issued with.</p>
    <label class="label">Company name<input v-model="form.companyName" class="input" maxlength="100" required /></label>
    <label class="label">Address<textarea v-model="form.address" class="input" maxlength="500" /></label>
    <label class="label">Payment details, such as your bank account<textarea v-model="form.paymentDetails" class="input" maxlength="1000" /></label>
    <div class="grid gap-4 sm:grid-cols-3">
      <label class="label">Days to pay<input v-model.number="form.paymentDays" class="input" type="number" min="0" max="365" required /></label>
      <label class="label">Tax name<input v-model="form.taxLabel" class="input" maxlength="20" required /></label>
      <label class="label">Tax rate (%)<input v-model.number="percent" class="input" type="number" min="0" max="100" step="0.01" required /></label>
    </div>
    <p class="note">Leave the tax rate at 0 if you do not charge any.</p>
    <ErrorNote :message="error" />
    <div class="flex items-center gap-3">
      <button class="btn" :disabled="busy">Save settings</button>
      <span v-if="saved" role="status">Saved</span>
    </div>
  </form>
</template>
