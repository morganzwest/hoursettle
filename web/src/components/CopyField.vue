<script setup lang="ts">
import { CheckIcon, CopyIcon } from '@lucide/vue'
import { useClipboard } from '@vueuse/core'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import FormField from './FormField.vue'

defineProps<{ label: string; value: string; hint?: string }>()
const { copy, copied } = useClipboard({ legacy: true })
</script>

<template>
  <FormField v-slot="{ id }" :label="label" :hint="hint">
    <InputGroup>
      <InputGroupInput :id="id" :model-value="value" readonly class="font-mono text-xs" @focus="($event.target as HTMLInputElement).select()" />
      <InputGroupAddon align="inline-end">
        <InputGroupButton :aria-label="copied ? 'Copied' : `Copy ${label.toLowerCase()}`" @click="copy(value)">
          <component :is="copied ? CheckIcon : CopyIcon" />{{ copied ? 'Copied' : 'Copy' }}
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>
  </FormField>
</template>
