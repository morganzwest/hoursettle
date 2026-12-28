<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogFooter } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { toast } from 'vue-sonner'
import { api, ApiError, useAction } from '../api'
import { money } from '../format'
import type { Invoice } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'

// Brings a client's other drafts onto this one.
const props = defineProps<{ invoice: Invoice }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; stale: [] }>()

const others = computed(() => props.invoice.others ?? [])
const left = ref<number[]>([]) // not ticked
const picked = computed(() => others.value.filter((o) => !left.value.includes(o.id)))
const total = computed(() => picked.value.reduce((n, o) => n + o.subtotalPence, props.invoice.subtotalPence))
const fixes = computed(() => picked.value.some((o) => o.percent) || props.invoice.lines.some((l) => l.percentBasisPoints))
const hides = computed(() => !props.invoice.inPortal || picked.value.some((o) => o.hidden))
const { busy, error, run } = useAction()
watch(open, () => {
  left.value = []
  error.value = ''
})

const combine = () =>
  run(async () => {
    await api.post(`/invoices/${props.invoice.id}/combine`, { revision: props.invoice.revision, drafts: picked.value.map(({ id, revision }) => ({ id, revision })) }).catch((e) => {
      if (e instanceof ApiError && (e.status === 409 || e.status === 404)) emit('stale')
      throw e
    })
    toast.success(`${picked.value.length + 1} drafts combined`)
    open.value = false
    emit('saved')
  })
</script>

<template>
  <AppDialog v-model:open="open" title="Combine drafts" :description="`They become one invoice for ${invoice.buyerName}. You can move an agreement out again, but added lines, discounts and notes stay.`">
    <form class="space-y-4" @submit.prevent="combine">
      <div class="space-y-2.5">
        <div v-for="o in others" :key="o.id" class="flex items-start gap-2.5">
          <Checkbox :id="`draft-${o.id}`" class="mt-0.5" :model-value="!left.includes(o.id)" @update:model-value="left = $event === true ? left.filter((id) => id !== o.id) : [...left, o.id]" />
          <Label :for="`draft-${o.id}`" class="flex-1 leading-snug font-normal">{{ o.name }}</Label>
          <span>{{ money(o.subtotalPence) }}</span>
        </div>
      </div>
      <p class="flex justify-between gap-4 border-t pt-3"><span class="text-muted-foreground">With this one</span><span class="font-medium">{{ money(total) }}{{ invoice.taxRateBasisPoints ? ` before ${invoice.taxLabel}` : '' }}</span></p>
      <p v-if="fixes" class="text-muted-foreground">Percentage discounts stay at what they come to now, so they do not cover what joins them.</p>
      <p v-if="hides" class="text-muted-foreground">{{ invoice.inPortal ? 'One of these' : 'This draft' }} is hidden from the portal, so the invoice will be too.</p>
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :disabled="!picked.length" :aria-disabled="busy">Combine {{ picked.length + 1 }} drafts</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
