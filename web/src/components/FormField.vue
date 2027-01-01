<script setup lang="ts">
import { useId } from 'vue'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'

defineProps<{ label: string; hint?: string }>()
const id = useId()
</script>

<template>
  <Field class="min-w-0">
    <FieldLabel :id="`${id}-label`" :for="id">{{ label }}</FieldLabel>
    <slot :id="id" :hint-id="hint && `${id}-hint`" />
    <FieldDescription v-if="hint" :id="`${id}-hint`">{{ hint }}</FieldDescription>
  </Field>
</template>
