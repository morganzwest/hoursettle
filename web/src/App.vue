<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useAction } from './api'
import { isManager, signOut, user } from './session'

const route = useRoute()
const links = computed(() =>
  isManager.value
    ? [
        ['/month-end', 'Month end'],
        ['/week', 'Time'],
        ['/clients', 'Clients'],
        ['/projects', 'Projects'],
        ['/invoices', 'Invoices'],
        ['/team', 'Team'],
        ['/settings', 'Settings'],
      ]
    : [
        ['/week', 'My week'],
        ['/projects', 'Projects'],
      ],
)
const { busy, run } = useAction()
</script>

<template>
  <div class="mx-auto min-h-dvh max-w-[1080px] px-4 pb-16 sm:px-6 print:max-w-none print:p-0">
    <header v-if="user && !route.meta.open" class="flex flex-wrap items-center gap-x-6 border-b border-rule pt-3 print:hidden">
      <RouterLink to="/" class="py-2 text-[1.1rem] font-[750] tracking-[-0.01em] [font-stretch:112%]">Hoursettle</RouterLink>
      <nav aria-label="Main" class="order-last -mx-4 flex w-screen gap-5 overflow-x-auto px-4 md:order-none md:mx-0 md:w-auto md:flex-1 md:px-0">
        <RouterLink
          v-for="[to, label] in links"
          :key="to"
          :to="to!"
          class="border-b-2 border-transparent py-3 whitespace-nowrap text-soft hover:text-ink"
          active-class="!border-ink font-semibold !text-ink"
          >{{ label }}</RouterLink
        >
      </nav>
      <div class="ml-auto flex items-center gap-3 text-soft">
        <span>{{ user.name.split(' ')[0] }}</span>
        <button class="link" :disabled="busy" @click="run(signOut)">Sign out</button>
      </div>
    </header>
    <main><RouterView /></main>
  </div>
</template>
