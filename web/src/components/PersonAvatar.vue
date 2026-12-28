<script setup lang="ts">
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { initials } from '../format'

defineProps<{ name: string }>()
</script>

<template>
  <Avatar class="size-7" aria-hidden="true"><AvatarFallback class="text-xs text-foreground/75">{{ initials(name) }}</AvatarFallback></Avatar>
</template>
