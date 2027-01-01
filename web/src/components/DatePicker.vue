<script setup lang="ts">
import { type DateValue, parseDate } from '@internationalized/date'
import { CalendarIcon, XIcon } from '@lucide/vue'
import { computed, ref, useAttrs, useId } from 'vue'
import { Button } from '@/components/ui/button'
import { Calendar } from '@/components/ui/calendar'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { mediumDate } from '../format'

// A date as text, 2026-03-31, or empty for none.
const props = defineProps<{ min?: string; max?: string; optional?: boolean; placeholder?: string }>()
const model = defineModel<string>({ required: true })
defineOptions({ inheritAttrs: false })

// A label takes the place of what is in a button, so name both: the label,
// which is FormField's or the button's own aria-label, and then the date.
const attrs = useAttrs()
const own = useId()
const id = computed(() => (attrs.id as string | undefined) ?? own)
const labelledBy = computed(() => `${attrs['aria-label'] ? id.value : `${id.value}-label`} ${id.value}-date`)

const open = ref(false)
const parse = (text?: string) => (text ? parseDate(text) : undefined)
const value = computed(() => parse(model.value))
const min = computed(() => parse(props.min))
const max = computed(() => parse(props.max))
function choose(d?: DateValue) {
  if (d) model.value = d.toString()
  open.value = false
}
</script>

<template>
  <div class="flex gap-1">
    <Popover v-model:open="open">
      <PopoverTrigger as-child>
        <Button variant="outline" class="min-w-0 flex-1 justify-start px-3 font-normal" :class="{ 'text-muted-foreground': !model }" v-bind="$attrs" :id="id" :aria-labelledby="labelledBy">
          <CalendarIcon class="text-muted-foreground" />
          <span :id="`${id}-date`" class="truncate">{{ model ? mediumDate(model) : (placeholder ?? 'Choose a date') }}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" class="w-auto p-0">
        <Calendar
          layout="month-and-year"
          locale="en-GB"
          :week-starts-on="1"
          :model-value="value"
          :default-placeholder="value ?? min"
          :min-value="min"
          :max-value="max"
          initial-focus
          @update:model-value="choose($event as DateValue | undefined)"
        />
      </PopoverContent>
    </Popover>
    <Button v-if="optional && model" type="button" variant="ghost" size="icon" aria-label="Clear the date" @click="model = ''"><XIcon /></Button>
  </div>
</template>
