<script setup lang="ts">
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import FormField from './FormField.vue'

defineProps<{ label: string; hint?: string; multiline?: boolean }>()
const model = defineModel<string | number>()
defineOptions({ inheritAttrs: false })
</script>

<template>
  <FormField v-slot="{ id, hintId }" :label="label" :hint="hint">
    <component :is="multiline ? Textarea : Input" :id="id" v-model="model" :aria-describedby="hintId" v-bind="$attrs" />
  </FormField>
</template>
