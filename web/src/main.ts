import './style.css'
import { createApp } from 'vue'
import { onSignedOut } from './api'
import App from './App.vue'
import { portal } from './portal/session'
import { router } from './router'
import { user } from './session'

onSignedOut(() => {
  // Only when a session has run out. A full load clears the old one's data.
  const next = '?next=' + encodeURIComponent(router.currentRoute.value.fullPath)
  if (portal.value?.contact) location.assign('/portal/login' + next)
  else if (user.value) location.assign('/login' + next)
})

createApp(App).use(router).mount('#app')
