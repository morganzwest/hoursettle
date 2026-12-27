import '@fontsource-variable/archivo/wdth.css'
import './style.css'
import { createApp } from 'vue'
import { onSignedOut } from './api'
import App from './App.vue'
import { router } from './router'
import { user } from './session'

onSignedOut(() => {
  // Only when a session has run out. A full load clears the old one's data.
  if (user.value) location.assign('/login?next=' + encodeURIComponent(router.currentRoute.value.fullPath))
})

createApp(App).use(router).mount('#app')
