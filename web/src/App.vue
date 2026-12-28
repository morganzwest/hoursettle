<script setup lang="ts">
import { ChevronRightIcon } from '@lucide/vue'
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'
import { SidebarInset, SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar'
import { Toaster } from '@/components/ui/sonner'
import { needsSignIn } from './api'
import AppDialog from './components/AppDialog.vue'
import AppSidebar from './components/AppSidebar.vue'
import { can, signOut, user } from './session'
import { theme } from './theme'

const route = useRoute()
/** Not everyone who can open an invoice can see the list of them. */
const parent = computed(() => (route.meta.from?.[0] === '/invoices' && !can('billing') ? (['/clients', 'Clients'] as const) : route.meta.from))
const inside = computed(() => !!user.value && !!route.meta.scope)
</script>

<template>
  <SidebarProvider v-if="inside">
    <AppSidebar />
    <SidebarInset class="min-w-0">
      <header class="flex h-12 shrink-0 items-center gap-2 border-b px-4 print:hidden">
        <SidebarTrigger class="-ml-1.5" />
        <Separator orientation="vertical" class="mr-1 data-[orientation=vertical]:h-4 data-[orientation=vertical]:self-center" />
        <nav aria-label="Where you are" class="flex min-w-0 items-center gap-1.5 text-sm">
          <template v-if="parent">
            <RouterLink :to="parent[0]" class="text-muted-foreground hover:text-foreground">{{ parent[1] }}</RouterLink>
            <ChevronRightIcon class="size-3.5 text-muted-foreground" />
          </template>
          <span>{{ route.meta.title }}</span>
        </nav>
      </header>
      <div class="mx-auto w-full max-w-6xl p-4 pb-16 md:p-6 md:pb-16 print:max-w-none print:p-0">
        <!-- A page about one thing starts afresh when that thing changes. -->
        <RouterView :key="route.path" />
      </div>
    </SidebarInset>
  </SidebarProvider>
  <RouterView v-else />

  <AppDialog v-model:open="needsSignIn" title="Sign in again" description="This affects who can get in, so it needs a sign-in from the last 15 minutes. Anything you have not saved on this page will be lost.">
    <Button @click="signOut(route.fullPath)">Sign in again</Button>
  </AppDialog>
  <Toaster :theme="theme" />
</template>
