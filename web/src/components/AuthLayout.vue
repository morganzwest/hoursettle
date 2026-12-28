<script setup lang="ts">
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

defineProps<{ title: string; description?: string }>()
</script>

<template>
  <main class="flex min-h-svh flex-col items-center justify-center gap-7 bg-sidebar p-4 sm:p-6">
    <p class="flex items-center gap-2 font-semibold"><img src="/icon.svg" alt="" class="size-8" />Hoursettle</p>
    <Card boxed class="w-full max-w-md gap-6 py-9">
      <CardHeader class="px-6! text-center sm:px-9!">
        <h1><CardTitle class="text-2xl">{{ title }}</CardTitle></h1>
        <CardDescription v-if="description">{{ description }}</CardDescription>
      </CardHeader>
      <CardContent class="px-6! sm:px-9!"><slot /></CardContent>
    </Card>
  </main>
</template>
