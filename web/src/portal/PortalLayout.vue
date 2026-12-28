<script setup lang="ts">
import { ChevronDownIcon, KeyRoundIcon, LogOutIcon, MonitorIcon, MoonIcon, SunIcon } from '@lucide/vue'
import { reactive, ref, watchEffect } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { api, useAction } from '../api'
import AppDialog from '../components/AppDialog.vue'
import CompanyLogo from '../components/CompanyLogo.vue'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import { theme } from '../theme'
import { brandStyle, leavePortal, portal } from './session'

const props = defineProps<{ title: string }>()
watchEffect(() => (document.title = `${props.title}, ${portal.value!.company}`))
// On the page itself, so that menus and dialogs get the colour as well.
for (const [name, value] of Object.entries(brandStyle(portal.value!.colour))) document.documentElement.style.setProperty(name, value)

const themes = [['light', 'Light', SunIcon], ['dark', 'Dark', MoonIcon], ['system', 'Match the computer', MonitorIcon]] as const

const changing = ref(false)
const password = reactive({ current: '', new: '' })
const { busy, error, run } = useAction()
const save = async () => {
  if (!(await run(() => api.post('/portal/password', password)))) return
  changing.value = false
  Object.assign(password, { current: '', new: '' })
  toast.success('Password changed. Other devices have been signed out.')
}
</script>

<template>
  <div class="min-h-svh">
    <header class="border-b print:hidden">
      <div class="mx-auto flex min-h-18 max-w-[74rem] items-center justify-between gap-4 px-4 py-3 md:px-8">
        <RouterLink to="/portal" class="flex min-w-0 items-center gap-3" :aria-label="`${portal!.company}, home`"><CompanyLogo :version="portal!.logo" :name="portal!.company!" class="h-8" /></RouterLink>
        <DropdownMenu>
          <DropdownMenuTrigger as-child>
            <Button variant="ghost" class="h-auto min-w-0 py-1 text-left" :aria-label="`${portal!.contact!.name}, account menu`">
              <span class="grid min-w-0 leading-tight"><span class="truncate font-medium">{{ portal!.contact!.name }}</span><span class="truncate text-xs font-normal text-muted-foreground">{{ portal!.contact!.clientName }}</span></span>
              <ChevronDownIcon />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" class="w-56">
            <DropdownMenuLabel class="truncate font-normal text-muted-foreground">{{ portal!.contact!.email }}</DropdownMenuLabel>
            <DropdownMenuItem @select="changing = true"><KeyRoundIcon />Change password</DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuLabel>Theme</DropdownMenuLabel>
            <DropdownMenuRadioGroup v-model="theme">
              <DropdownMenuRadioItem v-for="[value, label, icon] in themes" :key="value" :value="value"><component :is="icon" />{{ label }}</DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>
            <DropdownMenuSeparator />
            <DropdownMenuItem @select="leavePortal"><LogOutIcon />Sign out</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </header>
    <main class="mx-auto max-w-[74rem] p-4 pt-6 pb-12 text-sm md:px-8 md:pt-10 md:pb-16 print:max-w-none print:p-0"><slot /></main>

    <AppDialog v-model:open="changing" title="Change password">
      <form class="space-y-4" @submit.prevent="save">
        <input type="email" :value="portal!.contact!.email" autocomplete="username" hidden readonly />
        <TextField v-model="password.current" label="Current password" type="password" autocomplete="current-password" required />
        <TextField v-model="password.new" label="New password" hint="At least 10 characters." type="password" autocomplete="new-password" minlength="10" required />
        <ErrorNote :message="error" />
        <DialogFooter><Button type="button" variant="outline" @click="changing = false">Cancel</Button><Button :disabled="busy">Change password</Button></DialogFooter>
      </form>
    </AppDialog>
  </div>
</template>
