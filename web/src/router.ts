import { createRouter, createWebHistory } from 'vue-router'
import { isManager, loadSession, user } from './session'

declare module 'vue-router' {
  interface RouteMeta {
    title: string
    /** Open without signing in. */
    open?: boolean
    manager?: boolean
  }
}

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: (_to, _from, saved) => saved ?? { top: 0 },
  routes: [
    // The guard below sends each person to their own home page.
    { path: '/', component: () => import('./pages/MissingPage.vue'), meta: { title: 'Home' } },
    { path: '/login', component: () => import('./pages/LoginPage.vue'), meta: { title: 'Sign in', open: true } },
    { path: '/setup', component: () => import('./pages/SetupPage.vue'), meta: { title: 'Set up', open: true } },
    { path: '/join/:secret', component: () => import('./pages/JoinPage.vue'), props: true, meta: { title: 'Welcome', open: true } },
    { path: '/week', component: () => import('./pages/WeekPage.vue'), meta: { title: 'Time' } },
    { path: '/projects', component: () => import('./pages/ProjectsPage.vue'), meta: { title: 'Projects' } },
    { path: '/month-end', component: () => import('./pages/MonthEndPage.vue'), meta: { title: 'Month end', manager: true } },
    { path: '/clients', component: () => import('./pages/ClientsPage.vue'), meta: { title: 'Clients', manager: true } },
    { path: '/agreements/:id', component: () => import('./pages/AgreementPage.vue'), props: true, meta: { title: 'Agreement', manager: true } },
    { path: '/invoices', component: () => import('./pages/InvoicesPage.vue'), meta: { title: 'Invoices', manager: true } },
    { path: '/invoices/:id', component: () => import('./pages/InvoicePage.vue'), props: true, meta: { title: 'Invoice', manager: true } },
    { path: '/team', component: () => import('./pages/TeamPage.vue'), meta: { title: 'Team', manager: true } },
    { path: '/settings', component: () => import('./pages/SettingsPage.vue'), meta: { title: 'Settings', manager: true } },
    { path: '/:rest(.*)*', component: () => import('./pages/MissingPage.vue'), meta: { title: 'Page not found' } },
  ],
})

// The API enforces access. This only saves people from pages that would refuse them.
router.beforeEach(async (to) => {
  const { needsSetup } = await loadSession()
  if (needsSetup) return to.path === '/setup' || '/setup'
  if (!user.value) {
    if (to.path === '/setup') return '/login'
    return to.meta.open || { path: '/login', query: to.path === '/' ? {} : { next: to.fullPath } }
  }
  if (['/', '/login', '/setup'].includes(to.path)) return isManager.value ? '/month-end' : '/week'
  if (to.meta.manager && !isManager.value) return '/week'
  return true
})

router.afterEach((to) => {
  document.title = `${to.meta.title}, Hoursettle`
})
