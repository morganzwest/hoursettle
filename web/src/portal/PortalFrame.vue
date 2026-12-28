<script setup lang="ts">
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import CompanyLogo from '../components/CompanyLogo.vue'
import { brandStyle, portal } from './session'

// Around the portal's sign-in pages.
defineProps<{ title: string; description?: string }>()
</script>

<template>
  <main class="flex min-h-svh flex-col items-center justify-center gap-6 bg-muted/60 p-4 sm:p-6 dark:bg-background" :style="brandStyle(portal?.colour)">
    <CompanyLogo v-if="portal?.company" :version="portal.logo" :name="portal.company" class="h-10 text-base" />
    <Card class="w-full max-w-sm py-6">
      <CardHeader class="px-6 text-center">
        <h1><CardTitle class="text-xl">{{ title }}</CardTitle></h1>
        <CardDescription v-if="description">{{ description }}</CardDescription>
      </CardHeader>
      <CardContent v-if="$slots.default" class="px-6"><slot /></CardContent>
    </Card>
  </main>
</template>
