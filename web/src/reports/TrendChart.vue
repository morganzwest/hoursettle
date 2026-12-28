<script setup lang="ts">
import { computed } from 'vue'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { clock, longDate, longMonth, short, shortDate, shortMonth } from '../format'
import type { TimeReport } from '../types'

// Hours through a period, with billable time at the bottom of each bar.
const props = defineProps<{ trend: TimeReport['trend'] }>()
const points = computed(() => props.trend.points)
const top = computed(() => Math.max(...points.value.map((p) => p.totalMinutes)) || 1)
const few = computed(() => points.value.length <= 16)
/** Enough labels to find your way, without them touching. A narrow screen gets every third one of those. */
const every = computed(() => Math.ceil(points.value.length / 14))
const labelled = (i: number) => i % every.value === 0
const label = (key: string) => (props.trend.unit === 'month' ? shortMonth(key) + (points.value.length > 12 ? ` ${key.slice(2, 4)}` : '') : shortDate(key))
const name = (key: string) => (props.trend.unit === 'month' ? longMonth(key) : props.trend.unit === 'week' ? `Week from ${longDate(key)}` : longDate(key))
const height = (minutes: number) => `calc(${minutes / top.value} * (100% - 1.5rem))`
</script>

<template>
  <div>
    <ul class="mb-1 flex gap-4 text-xs text-muted-foreground">
      <li class="flex items-center gap-1.5"><span class="size-2.5 rounded-[3px] bg-foreground/80" />Billable</li>
      <li class="flex items-center gap-1.5"><span class="size-2.5 rounded-[3px] bg-foreground/30" />Not billable</li>
    </ul>
    <div role="group" :aria-label="`Hours each ${trend.unit}`" class="grid h-36 auto-cols-fr grid-flow-col" :class="few ? 'gap-2' : 'gap-0.5'">
      <Tooltip v-for="(p, i) in points" :key="p.key">
        <TooltipTrigger as-child>
          <div tabindex="0" role="img" class="group flex min-w-0 flex-col rounded-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50" :aria-label="`${name(p.key)}: ${clock(p.totalMinutes)} hours, ${clock(p.billableMinutes)} billable`">
            <div class="flex min-h-0 flex-1 flex-col items-center justify-end border-b">
              <span v-if="few" class="mb-1 text-xs font-medium">{{ p.totalMinutes ? short(p.totalMinutes) : '' }}</span>
              <div v-if="p.totalMinutes > p.billableMinutes" class="w-full max-w-12 shrink-0 rounded-t-[3px] bg-foreground/30 group-hover:bg-foreground/45" :class="{ 'mb-0.5': p.billableMinutes }" :style="{ height: height(p.totalMinutes - p.billableMinutes) }" />
              <div class="w-full max-w-12 shrink-0 bg-foreground/80 group-hover:bg-foreground" :class="{ 'rounded-t-[3px]': p.totalMinutes === p.billableMinutes }" :style="{ height: height(p.billableMinutes) }" />
            </div>
            <span class="mt-1.5 h-4 overflow-visible text-center text-xs whitespace-nowrap text-muted-foreground"><span v-if="labelled(i)" :class="{ 'max-lg:hidden': points.length > 6 && i % (every * 3) }">{{ label(p.key) }}</span></span>
          </div>
        </TooltipTrigger>
        <TooltipContent>{{ name(p.key) }}: {{ clock(p.totalMinutes) }}, {{ clock(p.billableMinutes) }} billable</TooltipContent>
      </Tooltip>
    </div>
  </div>
</template>
