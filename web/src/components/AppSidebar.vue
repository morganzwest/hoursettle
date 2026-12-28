<script setup lang="ts">
import {
  ArrowLeftIcon, Building2Icon, CalendarCheckIcon, ChartColumnIcon, ChevronsUpDownIcon, ClockIcon, CreditCardIcon, DoorOpenIcon, FileUpIcon, FolderIcon, HistoryIcon, KeyRoundIcon,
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
  SidebarMenuBadge, SidebarMenuItem, SidebarRail, SidebarTrigger, useSidebar,
} from '@/components/ui/sidebar'
import { can, roleNames, signOut, user } from '../session'
import { theme } from '../theme'
import { features, refreshTodo, todo } from '../time'
import type { Scope } from '../types'
import PersonAvatar from './PersonAvatar.vue'

const route = useRoute()
type Link = [to: string, name: string, icon: typeof ClockIcon, scope?: Scope]
const main = computed<[string, Scope, Link[]][]>(() => [
  ['Clients', 'clients', [['/dashboard', 'Dashboard', LayoutDashboardIcon], ['/clients', 'Clients', Building2Icon], ['/teams', 'Teams', UsersIcon]]],
  ['Work', 'work', [['/week', 'Time', ClockIcon], ...(features.value.approver ? [['/approvals', 'Approvals', ListChecksIcon] as Link] : []), ['/projects', 'Projects', FolderIcon], ['/import', 'Import', FileUpIcon, 'billing']]],
  ['Billing', 'billing', [['/month-end', 'Month end', CalendarCheckIcon], ['/invoices', 'Invoices', ReceiptTextIcon], ['/reports', 'Reports', ChartColumnIcon], ['/profit', 'Profit', TrendingUpIcon, 'admin']]],
])
const settings: [string, Scope, Link[]][] = [
  ['Company', 'admin', [['/settings', 'Company', SettingsIcon], ['/people', 'People', UserCogIcon], ['/time-settings', 'Time settings', TimerIcon]]],
  ['Clients', 'admin', [['/email', 'Email', MailIcon], ['/client-portal', 'Client portal', DoorOpenIcon], ['/online-payment', 'Online payment', CreditCardIcon]]],
  ['Access', 'admin', [['/authentication', 'Authentication', KeyRoundIcon], ['/connections', 'Connections', PlugIcon], ['/activity', 'Activity', HistoryIcon]]],
]
// Among the settings, their own menu takes the place of the main one.
const inSettings = computed(() => can('admin') && settings.some(([, , links]) => links.some(([to]) => to === route.path)))
const groups = computed(() => (inSettings.value ? settings : main.value).filter(([, scope]) => can(scope)).map(([label, , links]) => ({ label, links: links.filter((l) => !l[3] || can(l[3])) })))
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
  <Sidebar variant="inset" collapsible="icon" class="print:hidden">
    <SidebarHeader class="group-data-[collapsible=icon]:items-center">
      <div class="flex items-center gap-1 px-2 group-data-[collapsible=icon]:flex-col group-data-[collapsible=icon]:px-0">
        <RouterLink to="/" class="flex min-w-0 flex-1 items-center gap-3 rounded-lg p-1.5 text-base font-semibold outline-hidden focus-visible:ring-2 focus-visible:ring-sidebar-ring" @click="setOpenMobile(false)">
          <img src="/icon.svg" alt="" class="size-7.5 shrink-0" />
          <span class="truncate group-data-[collapsible=icon]:sr-only">Hoursettle</span>
        </RouterLink>
        <SidebarTrigger class="text-muted-foreground max-md:hidden" />
      </div>
    </SidebarHeader>
    <SidebarContent>
      <nav :aria-label="inSettings ? 'Settings' : 'Main'">
        <SidebarGroup v-if="inSettings">
          <SidebarMenu>
            <SidebarMenuItem>
              <!-- On a phone the menu stays open, as this leads to more of it. -->
              <SidebarMenuButton as-child tooltip="Leave settings"><RouterLink to="/"><ArrowLeftIcon /><span>Leave settings</span></RouterLink></SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarGroup>
        <SidebarGroup v-for="g in groups" :key="g.label">
          <SidebarGroupLabel>{{ g.label }}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem v-for="[to, name, icon] in g.links" :key="to">
                <SidebarMenuButton as-child :is-active="active(to)" :tooltip="name">
                  <RouterLink :to="to" @click="setOpenMobile(false)"><component :is="icon" /><span>{{ name }}</span><span v-if="waiting[to]?.[0]" class="sr-only">, {{ waiting[to]![0] }} {{ waiting[to]![1] }}</span></RouterLink>
                </SidebarMenuButton>
                <SidebarMenuBadge v-if="waiting[to]?.[0]" aria-hidden="true">{{ waiting[to]![0] }}</SidebarMenuBadge>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </nav>
    </SidebarContent>
    <SidebarFooter>
      <SidebarMenu class="gap-1.5">
        <SidebarMenuItem v-if="can('billing') && !inSettings">
          <SidebarMenuButton v-if="can('admin')" as-child tooltip="Settings"><RouterLink to="/settings"><SettingsIcon /><span>Settings</span></RouterLink></SidebarMenuButton>
          <SidebarMenuButton v-else as-child :is-active="active('/people')" tooltip="People"><RouterLink to="/people" @click="setOpenMobile(false)"><UserCogIcon /><span>People</span></RouterLink></SidebarMenuButton>
        </SidebarMenuItem>
        <SidebarMenuItem>
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <SidebarMenuButton size="lg" :aria-label="`${user!.name}, account menu`">
                <PersonAvatar :name="user!.name" class="size-9" />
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
