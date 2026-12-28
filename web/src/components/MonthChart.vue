<script setup lang="ts">
import { computed } from 'vue'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { longMonth, shortMonth } from '../format'

// One figure a month. The last month is not over yet, so it is drawn lighter.
const props = defineProps<{ label: string; points: { month: string; value: number }[]; format: (value: number) => string }>()
const top = computed(() => Math.max(...props.points.map((p) => p.value)) || 1)
</script>

<template>
  <div role="group" :aria-label="label" class="grid h-32 auto-cols-fr grid-flow-col gap-2">
    <Tooltip v-for="(p, i) in points" :key="p.month">
      <TooltipTrigger as-child>
        <div tabindex="0" class="group flex min-w-0 flex-col rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring/50" :aria-label="`${longMonth(p.month)}: ${format(p.value)}`">
          <div class="flex min-h-0 flex-1 flex-col items-center justify-end border-b">
            <span class="mb-1 text-xs font-medium">{{ p.value ? format(p.value) : '' }}</span>
            <div
              class="w-full max-w-10 shrink-0 rounded-t transition-colors"
              :class="i === points.length - 1 ? 'bg-foreground/35 group-hover:bg-foreground/50' : 'bg-foreground/80 group-hover:bg-foreground'"
              :style="{ height: `calc(${p.value / top} * (100% - 1.5rem))` }"
            />
          </div>
          <span class="mt-1.5 text-center text-xs text-muted-foreground">{{ shortMonth(p.month) }}</span>
        </div>
      </TooltipTrigger>
      <TooltipContent>{{ longMonth(p.month) }}{{ i === points.length - 1 ? ' so far' : '' }}: {{ format(p.value) }}</TooltipContent>
    </Tooltip>
  </div>
</template>
