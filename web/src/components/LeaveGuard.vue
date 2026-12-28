<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { guards, isGoing } from '../leaving'
import ConfirmDialog from './ConfirmDialog.vue'

// Asks before leaving a form with changes that are not saved.
const props = defineProps<{ changed: boolean }>()
const leaving = ref(false)
let answer: ((go: boolean) => void) | undefined
const ask = () => {
  if (!props.changed) return true
  answer?.(false) // to where they were going before
  leaving.value = true
  return new Promise<boolean>((resolve) => (answer = resolve))
}
onBeforeRouteLeave(ask)
onBeforeRouteUpdate(ask) // such as to another tab of the page
const unload = (e: BeforeUnloadEvent) => props.changed && !isGoing() && e.preventDefault()
onMounted(() => {
  addEventListener('beforeunload', unload)
  guards.add(ask)
})
onBeforeUnmount(() => {
  removeEventListener('beforeunload', unload)
  guards.delete(ask)
})
</script>

<template>
  <ConfirmDialog v-model:open="leaving" title="Leave without saving?" description="What you changed here will be lost." confirm="Leave" cancel="Stay" destructive :action="async () => answer?.(true)" @update:open="$event || answer?.(false)" />
</template>
