<script setup lang="ts">
import { useId } from 'vue'
import { Field, FieldContent, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'

defineProps<{ label: string; hint?: string; disabled?: boolean }>()
const model = defineModel<boolean>({ required: true })
const id = useId()
</script>

<template>
  <Field orientation="horizontal">
    <FieldContent>
      <FieldLabel :for="id">{{ label }}</FieldLabel>
      <FieldDescription v-if="hint" :id="`${id}-hint`">{{ hint }}</FieldDescription>
    </FieldContent>
    <Switch :id="id" :aria-describedby="hint && `${id}-hint`" v-model="model" :disabled="disabled" />
  </Field>
</template>
