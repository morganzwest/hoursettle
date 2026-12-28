<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Button } from '@/components/ui/button'
import { SidebarInset, SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { keepFocus, needsSignIn } from './api'
import AppDialog from './components/AppDialog.vue'
import AppSidebar from './components/AppSidebar.vue'
import LiveTimer from './components/LiveTimer.vue'
import { signOut, user } from './session'
import { theme } from './theme'
import { features } from './time'

const route = useRoute()
const inside = computed(() => !!user.value && !!route.meta.scope)
// What was pressed before it asked may have closed since.
watch(needsSignIn, (on) => on || keepFocus())
</script>

<template>
  <SidebarProvider v-if="inside">
    <AppSidebar />
    <SidebarInset class="min-w-0">
      <!-- It scrolls away with a mouse, unless it holds a running timer or the button
           that saves the page. On a phone, a timer that is running shares the top row
           with the title, and the page's buttons get a row of their own. -->
      <header class="group/top sticky top-0 z-20 bg-background max-md:border-b md:not-has-[[form],[data-running]]:static md:-top-5 md:rounded-t-2xl print:hidden">
        <div class="mx-auto flex min-h-14 max-w-[80.5rem] items-start gap-2 px-3 py-2 max-sm:group-has-data-running/top:flex-wrap md:gap-3 md:px-7 md:pt-9 lg:px-11">
        <SidebarTrigger class="mt-0.5 md:hidden" />
        <!-- Each page puts its title and buttons here. See PageHeader. -->
        <div id="bar" class="flex min-h-10 min-w-0 flex-1 max-md:[&_[data-slot=button]]:h-9 max-md:[&_[data-slot=button]]:px-2.5 flex-wrap items-center md:items-end justify-between gap-x-4 gap-y-2 max-sm:group-has-data-running/top:contents" />
        <LiveTimer v-if="features.timer" class="md:self-end" />
        </div>
      </header>
      <div class="mx-auto w-full max-w-[80.5rem] p-4 pb-12 md:px-7 md:pt-7 lg:px-11 md:pb-16 print:max-w-none print:p-0">
        <!-- A page about one thing starts afresh when that thing changes. -->
        <RouterView :key="route.path" />
      </div>
    </SidebarInset>
  </SidebarProvider>
  <TooltipProvider v-else><RouterView /></TooltipProvider>

  <AppDialog v-model:open="needsSignIn" title="Sign in again" description="This needs a sign-in from the last 15 minutes, to be sure it is you. Anything you have not saved on this page will be lost.">
    <Button @click="signOut(route.fullPath)">Sign in again</Button>
  </AppDialog>
  <Toaster :theme="theme" />
</template>
