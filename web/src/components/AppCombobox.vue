<script setup lang="ts" generic="T extends string | number | null">
import { CheckIcon, ChevronsUpDownIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import type { Option } from './options'

// A dropdown with a search box, for lists that grow.
const props = defineProps<{ options: Option<T>[]; placeholder?: string; search?: string; disabled?: boolean }>()
const model = defineModel<T>()
defineOptions({ inheritAttrs: false })

const open = ref(false)
const chosen = computed(() => props.options.find((o) => o.value === model.value))
function choose(o: Option<T>) {
  model.value = o.value
  open.value = false
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button variant="outline" role="combobox" :aria-expanded="open" :disabled="disabled" class="w-full justify-between px-3 font-normal" v-bind="$attrs">
        <span class="truncate" :class="{ 'text-muted-foreground': !chosen }">{{ chosen?.label ?? placeholder ?? 'Choose' }}</span>
        <ChevronsUpDownIcon class="text-muted-foreground" />
      </Button>
    </PopoverTrigger>
    <PopoverContent align="start" class="w-(--reka-popover-trigger-width) min-w-60 p-0">
      <Command>
        <CommandInput :placeholder="search ?? 'Search'" />
        <CommandEmpty>Nothing matches.</CommandEmpty>
        <CommandList>
          <!-- An item outside a group is an error. -->
          <CommandGroup>
            <CommandItem v-for="(o, i) in options" :key="i" :value="String(i)" :disabled="o.disabled" class="[&>svg:last-child]:hidden" @select="choose(o)">
              <span class="min-w-0 flex-1">
                <span class="block truncate">{{ o.label }}</span>
                <span v-if="o.hint" class="block truncate text-xs text-muted-foreground">{{ o.hint }}</span>
              </span>
              <span v-if="o.value === model"><CheckIcon /></span>
            </CommandItem>
          </CommandGroup>
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
</template>
