<script setup lang="ts">
import { CheckIcon } from '@lucide/vue'
import { Input } from '@/components/ui/input'
import { inkOn } from '../portal/session'
import FormField from './FormField.vue'

// A colour like #1d4ed8, or empty for the usual black.
const model = defineModel<string>({ required: true })
const presets = [['', 'Black'], ['#1d4ed8', 'Blue'], ['#0f766e', 'Teal'], ['#15803d', 'Green'], ['#b45309', 'Amber'], ['#b91c1c', 'Red'], ['#7e22ce', 'Purple']] as const
</script>

<template>
  <FormField v-slot="{ id }" label="Colour" hint="For buttons in the portal. Pick one, or type your own like #1d4ed8.">
    <div class="flex flex-wrap items-center gap-2">
      <button
        v-for="[value, name] in presets" :key="value" type="button" :aria-label="name" :aria-pressed="model.toLowerCase() === value"
        class="flex size-7 items-center justify-center rounded-full ring-1 ring-foreground/15 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        :style="{ background: value || '#171717', color: inkOn(value || '#171717') }" @click="model = value"
      ><CheckIcon v-if="model.toLowerCase() === value" class="size-4" /></button>
      <Input :id="id" v-model="model" class="w-28 font-mono" maxlength="7" pattern="#[0-9a-fA-F]{6}" placeholder="#1d4ed8" title="A colour like #1d4ed8" />
    </div>
  </FormField>
</template>
