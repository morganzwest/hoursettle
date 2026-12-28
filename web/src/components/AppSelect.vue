<script setup lang="ts" generic="T extends string | number | boolean | null">
import { computed } from 'vue'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import type { Option } from './options'

// The one dropdown for short lists. For long ones, see AppCombobox.
const props = defineProps<{ options: Option<T>[]; placeholder?: string; size?: 'sm' | 'default'; disabled?: boolean }>()
const model = defineModel<T>()
defineOptions({ inheritAttrs: false })

// The list works in text, so refer to each option by its place.
const place = computed({
  get: () => {
    const i = props.options.findIndex((o) => o.value === model.value)
    return i < 0 ? undefined : String(i)
  },
  set: (i) => (model.value = props.options[Number(i)]!.value),
})
const chosen = computed(() => props.options[Number(place.value)])
</script>

<template>
  <Select v-model="place" :disabled="disabled">
    <SelectTrigger class="w-full" :size="size" v-bind="$attrs">
      <SelectValue :placeholder="placeholder ?? 'Choose'">{{ chosen?.label ?? placeholder ?? 'Choose' }}</SelectValue>
    </SelectTrigger>
    <SelectContent position="popper" align="start" class="max-w-[calc(100vw-1rem)]">
      <SelectItem v-for="(o, i) in options" :key="i" :value="String(i)" :text-value="o.label" :disabled="o.disabled">
        <span class="block">
          {{ o.label }}
          <span v-if="o.hint" class="block max-w-[min(18rem,calc(100vw-6rem))] text-xs whitespace-normal text-muted-foreground">{{ o.hint }}</span>
        </span>
      </SelectItem>
    </SelectContent>
  </Select>
</template>
