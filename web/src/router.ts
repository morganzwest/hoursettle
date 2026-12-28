import { createRouter, createWebHistory } from 'vue-router'
import { loadPortal } from './portal/session'
import { can, loadSession, user } from './session'
import type { Component } from 'vue'
import type { Scope } from './types'

declare module 'vue-router' {
  interface RouteMeta {
    title: string
    /** What someone needs to see it. Without one, it is open without signing in. */
    scope?: Scope
    /** Part of the client portal, which has a sign-in of its own. */
    portal?: 'open' | 'signed in'
  }
}

const page = (path: string, title: string, scope: Scope | undefined, component: () => Promise<unknown>) => ({
  path, component: component as () => Promise<Component>, props: true, meta: { title, scope },
})

const portalPage = (path: string, title: string, portal: 'open' | 'signed in', component: () => Promise<unknown>) => ({
  path, component: component as () => Promise<Component>, props: true, meta: { title, portal },
})

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: (to, from, saved) => saved ?? (to.path === from.path ? false : { top: 0 }),
  routes: [
    // The guard below sends each person to their own home page.
    page('/', 'Home', 'work', () => import('./pages/MissingPage.vue')),
    page('/login', 'Sign in', undefined, () => import('./pages/LoginPage.vue')),
    page('/forgot', 'Forgotten password', undefined, () => import('./pages/ForgotPage.vue')),
    page('/setup', 'Set up', undefined, () => import('./pages/SetupPage.vue')),
    page('/join/:secret', 'Welcome', undefined, () => import('./pages/JoinPage.vue')),
    page('/week', 'Time', 'work', () => import('./pages/WeekPage.vue')),
    page('/projects', 'Projects', 'work', () => import('./pages/ProjectsPage.vue')),
    page('/approvals', 'Approvals', 'clients', () => import('./pages/ApprovalsPage.vue')),
    page('/time-settings', 'Time settings', 'admin', () => import('./pages/TimeSettingsPage.vue')),
    page('/account', 'Your account', 'work', () => import('./pages/AccountPage.vue')),
    page('/dashboard', 'Dashboard', 'clients', () => import('./pages/DashboardPage.vue')),
    page('/clients', 'Clients', 'clients', () => import('./pages/ClientsPage.vue')),
    page('/clients/:id', 'Client', 'clients', () => import('./pages/ClientPage.vue')),
    page('/clients/:id/portal', 'Portal', 'billing', () => import('./pages/ClientPortalPage.vue')),
    page('/teams', 'Teams', 'clients', () => import('./pages/TeamsPage.vue')),
    page('/agreements/:id', 'Agreement', 'clients', () => import('./pages/AgreementPage.vue')),
    page('/agreements/:id/other-terms', 'Try other terms', 'clients', () => import('./pages/OtherTermsPage.vue')),
    page('/invoices/:id', 'Invoice', 'clients', () => import('./pages/InvoicePage.vue')),
    page('/month-end', 'Month end', 'billing', () => import('./pages/MonthEndPage.vue')),
    page('/invoices', 'Invoices', 'billing', () => import('./pages/InvoicesPage.vue')),
    page('/import', 'Import', 'billing', () => import('./pages/ImportPage.vue')),
    page('/reports', 'Reports', 'billing', () => import('./pages/ReportsPage.vue')),
    page('/profit', 'Profit', 'admin', () => import('./pages/ProfitPage.vue')),
    page('/people', 'People', 'billing', () => import('./pages/PeoplePage.vue')),
    page('/settings', 'Company', 'admin', () => import('./pages/SettingsPage.vue')),
    page('/email', 'Email', 'admin', () => import('./pages/EmailPage.vue')),
    page('/client-portal', 'Client portal', 'admin', () => import('./pages/PortalSettingsPage.vue')),
    page('/online-payment', 'Online payment', 'admin', () => import('./pages/OnlinePaymentPage.vue')),
    page('/authentication', 'Authentication', 'admin', () => import('./pages/AuthenticationPage.vue')),
    page('/connections', 'Connections', 'admin', () => import('./pages/ConnectionsPage.vue')),
    page('/activity', 'Activity', 'admin', () => import('./pages/ActivityPage.vue')),
    portalPage('/portal', 'Home', 'signed in', () => import('./portal/PortalHomePage.vue')),
    portalPage('/portal/invoices/:id', 'Invoice', 'signed in', () => import('./portal/PortalInvoicePage.vue')),
    portalPage('/portal/login', 'Sign in', 'open', () => import('./portal/PortalLoginPage.vue')),
    portalPage('/portal/forgot', 'Forgotten password', 'open', () => import('./portal/PortalForgotPage.vue')),
    portalPage('/portal/join/:secret', 'Welcome', 'open', () => import('./portal/PortalJoinPage.vue')),
    page('/:rest(.*)*', 'Page not found', 'work', () => import('./pages/MissingPage.vue')),
  ],
})

// The API enforces access. This only saves people from pages that would refuse them.
router.beforeEach(async (to) => {
  if (to.meta.portal) {
    const { contact } = await loadPortal()
    if (['/portal/login', '/portal/forgot'].includes(to.path)) return !contact || '/portal'
    return !!contact || to.meta.portal === 'open' || { path: '/portal/login', query: to.path === '/portal' ? {} : { next: to.fullPath } }
  }
  const { needsSetup } = await loadSession()
  if (needsSetup) return to.path === '/setup' || '/setup'
  if (!user.value) {
    if (to.path === '/setup') return '/login'
    return !to.meta.scope || { path: '/login', query: to.path === '/' ? {} : { next: to.fullPath } }
  }
  const home = can('clients') ? '/dashboard' : '/week'
  if (['/', '/login', '/setup', '/forgot'].includes(to.path)) return home
  return !to.meta.scope || can(to.meta.scope) || home
})

router.afterEach((to, from) => {
  // PageHeader then puts in something more exact, if the page has one.
  if (!to.meta.portal && (to.path !== from.path || !document.title)) document.title = `${to.meta.title}, Hoursettle`
})
