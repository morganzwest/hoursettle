<script setup lang="ts">
import { CheckIcon, CopyIcon, DownloadIcon } from '@lucide/vue'
import { useClipboard } from '@vueuse/core'
import { Button } from '@/components/ui/button'

const props = defineProps<{ codes: string[] }>()
const emit = defineEmits<{ done: [] }>()
const { copy, copied } = useClipboard({ legacy: true })
function download() {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(new Blob([props.codes.join('\n') + '\n'], { type: 'text/plain' }))
  link.download = 'hoursettle-recovery-codes.txt'
  link.click()
  URL.revokeObjectURL(link.href)
}
</script>

<template>
  <div class="space-y-4">
    <p class="text-sm">Keep these recovery codes somewhere safe. Each one signs you in once if you lose your phone. They are not shown again.</p>
    <ul class="grid grid-cols-2 gap-x-4 gap-y-1.5 rounded-lg bg-muted p-3 text-center font-mono text-sm select-all">
      <li v-for="c in codes" :key="c">{{ c }}</li>
    </ul>
    <div class="grid grid-cols-2 gap-2">
      <Button type="button" variant="outline" @click="copy(codes.join('\n'))"><component :is="copied ? CheckIcon : CopyIcon" />{{ copied ? 'Copied' : 'Copy' }}</Button>
      <Button type="button" variant="outline" @click="download"><DownloadIcon />Download</Button>
    </div>
    <Button type="button" class="w-full" @click="emit('done')">I have saved them</Button>
  </div>
</template>
