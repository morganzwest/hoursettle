<script setup lang="ts">
import { CalendarIcon, XIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import type { Meeting } from '../types'

// A meeting that could be added to a day. It is not time yet, so it does not
// look like it.
defineProps<{ meeting: Meeting; project?: string; busy?: boolean }>()
defineEmits<{ add: []; change: []; ignore: [series: boolean]; restore: [] }>()
</script>

<template>
  <div class="rounded-md px-2 py-1 text-xs leading-snug text-muted-foreground max-md:flex max-md:items-center max-md:gap-2 max-md:py-1.5">
    <component :is="meeting.ignored ? 'div' : 'button'" class="block w-full min-w-0 flex-1 rounded-sm text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50" :title="meeting.ignored ? undefined : `${meeting.start} to ${meeting.end}, ${meeting.title || 'No title'}. Change it, then add it.`" @click="meeting.ignored || $emit('change')">
      <span class="flex items-start gap-1"><CalendarIcon class="mt-0.5 size-3 shrink-0" aria-label="From your calendar" /><span class="min-w-0">{{ meeting.start }} <span class="whitespace-nowrap">to {{ meeting.end }}</span></span></span>
      <span class="line-clamp-2 break-words" :class="{ 'text-foreground': !meeting.ignored }">{{ meeting.title || 'No title' }}</span>
      <span v-if="project" class="block truncate">{{ project }}</span>
    </component>
    <div class="flex shrink-0 gap-1 md:mt-1">
      <Button v-if="meeting.ignored" variant="outline" size="xs" class="text-foreground max-md:h-10 max-md:px-3" :aria-label="`Suggest again: ${meeting.title || 'No title'}`" :aria-disabled="busy" @click="$emit('restore')">Suggest again</Button>
      <template v-else>
        <Button variant="outline" size="xs" class="text-foreground max-md:h-10 max-md:px-3" :aria-label="`Add ${meeting.title || 'this meeting'} to your time`" :aria-disabled="busy" @click="$emit('add')">Add</Button>
        <DropdownMenu v-if="meeting.repeats">
          <DropdownMenuTrigger as-child><Button variant="ghost" size="icon-xs" class="max-md:size-10" :aria-label="`Ignore ${meeting.title || 'this meeting'}`" title="Ignore" :aria-disabled="busy"><XIcon /></Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end" class="w-auto">
            <DropdownMenuItem @select="$emit('ignore', false)">Ignore this one</DropdownMenuItem>
            <DropdownMenuItem @select="$emit('ignore', true)">Ignore every one of these</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button v-else variant="ghost" size="icon-xs" class="max-md:size-10" :aria-label="`Ignore ${meeting.title || 'this meeting'}`" title="Ignore" :aria-disabled="busy" @click="$emit('ignore', false)"><XIcon /></Button>
      </template>
    </div>
  </div>
</template>
