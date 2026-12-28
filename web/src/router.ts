import { createRouter, createWebHistory } from 'vue-router'
import { can, loadSession, user } from './session'
import type { Component } from 'vue'
import type { Scope } from './types'

declare module 'vue-router' {
  interface RouteMeta {
    title: string
    /** What someone needs to see it. Without one, it is open without signing in. */
    scope?: Scope
  }
}

const page = (path: string, title: string, scope: Scope | undefined, component: () => Promise<unknown>) => ({
  path, component: component as () => Promise<Component>, props: true, meta: { title, scope },
})

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: (to, from, saved) => saved ?? (to.path === from.path ? false : { top: 0 }),
  routes: [
    // The guard below sends each person to their own home page.
    page('/', 'Home', 'work', () => import('./pages/MissingPage.vue')),
    page('/login', 'Sign in', undefined, () => import('./pages/LoginPage.vue')),
    page('/setup', 'Set up', undefined, () => import('./pages/SetupPage.vue')),
    page('/join/:secret', 'Welcome', undefined, () => import('./pages/JoinPage.vue')),
    page('/week', 'Time', 'work', () => import('./pages/WeekPage.vue')),
    page('/projects', 'Projects', 'work', () => import('./pages/ProjectsPage.vue')),
    page('/account', 'Your account', 'work', () => import('./pages/AccountPage.vue')),
    page('/dashboard', 'Dashboard', 'clients', () => import('./pages/DashboardPage.vue')),
    page('/clients', 'Clients', 'clients', () => import('./pages/ClientsPage.vue')),
    page('/clients/:id', 'Client', 'clients', () => import('./pages/ClientPage.vue')),
    page('/teams', 'Teams', 'clients', () => import('./pages/TeamsPage.vue')),
    page('/agreements/:id', 'Agreement', 'clients', () => import('./pages/AgreementPage.vue')),
    page('/invoices/:id', 'Invoice', 'clients', () => import('./pages/InvoicePage.vue')),
    page('/month-end', 'Month end', 'billing', () => import('./pages/MonthEndPage.vue')),
    page('/invoices', 'Invoices', 'billing', () => import('./pages/InvoicesPage.vue')),
    page('/reports', 'Reports', 'billing', () => import('./pages/ReportsPage.vue')),
    page('/people', 'People', 'billing', () => import('./pages/PeoplePage.vue')),
    page('/settings', 'Company', 'admin', () => import('./pages/SettingsPage.vue')),
    page('/authentication', 'Authentication', 'admin', () => import('./pages/AuthenticationPage.vue')),
    page('/activity', 'Activity', 'admin', () => import('./pages/ActivityPage.vue')),
    page('/:rest(.*)*', 'Page not found', 'work', () => import('./pages/MissingPage.vue')),
  ],
})

// The API enforces access. This only saves people from pages that would refuse them.
router.beforeEach(async (to) => {
  const { needsSetup } = await loadSession()
  if (needsSetup) return to.path === '/setup' || '/setup'
  if (!user.value) {
    if (to.path === '/setup') return '/login'
    return !to.meta.scope || { path: '/login', query: to.path === '/' ? {} : { next: to.fullPath } }
  }
  const home = can('clients') ? '/dashboard' : '/week'
  if (['/', '/login', '/setup'].includes(to.path)) return home
  return !to.meta.scope || can(to.meta.scope) || home
})

router.afterEach((to, from) => {
  // PageHeader then puts in something more exact, if the page has one.
  if (to.path !== from.path || !document.title) document.title = `${to.meta.title}, Hoursettle`
})
