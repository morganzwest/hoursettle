<script setup lang="ts">
import {
  Building2Icon, CalendarCheckIcon, ChartColumnIcon, ChevronsUpDownIcon, ClockIcon, CreditCardIcon, DoorOpenIcon, FileUpIcon, FolderIcon, HistoryIcon, KeyRoundIcon,
  LayoutDashboardIcon, ListChecksIcon, LogOutIcon, MailIcon, MonitorIcon, MoonIcon, PlugIcon, ReceiptTextIcon, SettingsIcon, SunIcon, TimerIcon, TrendingUpIcon,
  UserCogIcon, UsersIcon,
} from '@lucide/vue'
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupContent, SidebarGroupLabel, SidebarHeader, SidebarMenu, SidebarMenuButton,
  SidebarMenuBadge, SidebarMenuItem, SidebarRail, useSidebar,
} from '@/components/ui/sidebar'
import { can, roleNames, signOut, user } from '../session'
import { theme } from '../theme'
import { features, refreshTodo, todo } from '../time'
import type { Scope } from '../types'
import PersonAvatar from './PersonAvatar.vue'

const groups = computed(() =>
  (
    [
      ['Clients', 'clients', [['/dashboard', 'Dashboard', LayoutDashboardIcon], ['/clients', 'Clients', Building2Icon], ['/teams', 'Teams', UsersIcon]]],
      ['Work', 'work', [['/week', 'Time', ClockIcon], ...(features.value.approver ? [['/approvals', 'Approvals', ListChecksIcon]] : []), ['/projects', 'Projects', FolderIcon], ['/import', 'Import', FileUpIcon, 'billing']]],
      ['Billing', 'billing', [['/month-end', 'Month end', CalendarCheckIcon], ['/invoices', 'Invoices', ReceiptTextIcon], ['/reports', 'Reports', ChartColumnIcon], ['/profit', 'Profit', TrendingUpIcon, 'admin']]],
      ['Admin', 'billing', [['/people', 'People', UserCogIcon], ['/settings', 'Company', SettingsIcon, 'admin'], ['/time-settings', 'Time settings', TimerIcon, 'admin'], ['/email', 'Email', MailIcon, 'admin'], ['/client-portal', 'Client portal', DoorOpenIcon, 'admin'], ['/online-payment', 'Online payment', CreditCardIcon, 'admin'], ['/authentication', 'Authentication', KeyRoundIcon, 'admin'], ['/connections', 'Connections', PlugIcon, 'admin'], ['/activity', 'Activity', HistoryIcon, 'admin']]],
    ] as [string, Scope, [string, string, typeof ClockIcon, Scope?][]][]
  )
    .filter(([, scope]) => can(scope))
    .map(([label, , links]) => ({ label, links: links.filter((l) => !l[3] || can(l[3])).map(([to, name, icon]) => ({ to, name, icon })) })),
)
const route = useRoute()
const active = (to: string) => route.path === to || route.path.startsWith(to + '/') || (to === '/clients' && route.path.startsWith('/agreements/'))
const { isMobile, setOpenMobile } = useSidebar()

// How many weeks are waiting for this person, in words for those who cannot see the number's place.
const waiting = computed<Record<string, [number, string]>>(() => ({
  '/week': [todo.value.mine, 'to submit'],
  '/approvals': [todo.value.approvals, 'to approve'],
}))
watch(() => route.path, refreshTodo, { immediate: true })
const themes = [
  ['light', 'Light', SunIcon],
  ['dark', 'Dark', MoonIcon],
  ['system', 'Match the computer', MonitorIcon],
] as const
</script>

<template>
  <Sidebar collapsible="icon" class="print:hidden">
    <SidebarHeader>
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton as-child class="group-data-[collapsible=icon]:p-1!">
            <RouterLink to="/" @click="setOpenMobile(false)">
              <img src="/icon.svg" alt="" class="-ml-0.5 size-6 group-data-[collapsible=icon]:ml-0" />
              <span class="font-semibold">Hoursettle</span>
            </RouterLink>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarHeader>
    <SidebarContent>
      <nav aria-label="Main">
        <SidebarGroup v-for="g in groups" :key="g.label">
          <SidebarGroupLabel>{{ g.label }}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem v-for="l in g.links" :key="l.to">
                <SidebarMenuButton as-child :is-active="active(l.to)" :tooltip="l.name">
                  <RouterLink :to="l.to" @click="setOpenMobile(false)"><component :is="l.icon" /><span>{{ l.name }}</span><span v-if="waiting[l.to]?.[0]" class="sr-only">, {{ waiting[l.to]![0] }} {{ waiting[l.to]![1] }}</span></RouterLink>
                </SidebarMenuButton>
                <SidebarMenuBadge v-if="waiting[l.to]?.[0]" aria-hidden="true">{{ waiting[l.to]![0] }}</SidebarMenuBadge>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </nav>
    </SidebarContent>
    <SidebarFooter>
      <SidebarMenu>
        <SidebarMenuItem>
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <SidebarMenuButton size="lg" :aria-label="`${user!.name}, account menu`">
                <PersonAvatar :name="user!.name" class="size-8" />
                <span class="grid flex-1 text-left leading-tight">
                  <span class="truncate font-medium">{{ user!.name }}</span>
                  <span class="truncate text-xs text-muted-foreground">{{ user!.role === 'member' && user!.teams.length ? user!.teams.map((t) => t.name).join(', ') : roleNames[user!.role] }}</span>
                </span>
                <ChevronsUpDownIcon />
              </SidebarMenuButton>
            </DropdownMenuTrigger>
            <DropdownMenuContent :side="isMobile ? 'top' : 'right'" align="end" class="w-56">
              <DropdownMenuLabel class="truncate font-normal text-muted-foreground">{{ user!.email }}</DropdownMenuLabel>
              <DropdownMenuItem as-child>
                <RouterLink to="/account" @click="setOpenMobile(false)"><KeyRoundIcon />Account and security</RouterLink>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuLabel>Theme</DropdownMenuLabel>
              <DropdownMenuRadioGroup v-model="theme">
                <DropdownMenuRadioItem v-for="[value, label, icon] in themes" :key="value" :value="value"><component :is="icon" />{{ label }}</DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
              <DropdownMenuSeparator />
              <DropdownMenuItem @select="signOut()"><LogOutIcon />Sign out</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarFooter>
    <SidebarRail />
  </Sidebar>
</template>
