<script setup lang="ts">
import { onUnmounted, watch } from 'vue'
import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { keepFocus, needsSignIn, useAction } from '../api'
import ErrorNote from './ErrorNote.vue'

// Asks before doing something, and stays open if it is refused, unless that is
// for want of a recent sign-in, which another dialog then asks for.
const props = defineProps<{ title: string; description: string; confirm: string; destructive?: boolean; cancel?: string; action: () => Promise<unknown> }>()
const open = defineModel<boolean>('open', { required: true })
// What opened it may have gone, such as a line of a menu.
watch(open, (on) => on || keepFocus())
onUnmounted(keepFocus)
const { busy, error, run } = useAction()
watch(open, (on) => on && (error.value = '')) // it is asked afresh
const go = async () => {
  if ((await run(props.action)) || needsSignIn.value) open.value = false
}
</script>

<template>
  <AlertDialog v-model:open="open">
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>{{ title }}</AlertDialogTitle>
        <AlertDialogDescription>{{ description }}</AlertDialogDescription>
      </AlertDialogHeader>
      <ErrorNote :message="error" />
      <AlertDialogFooter>
        <AlertDialogCancel>{{ cancel ?? 'Cancel' }}</AlertDialogCancel>
        <Button :variant="destructive ? 'destructive' : 'default'" :aria-disabled="busy" @click="go">{{ confirm }}</Button>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>
