import { ref, watch } from 'vue'

export type Theme = 'light' | 'dark' | 'system'

const saved = localStorage.getItem('theme')
export const theme = ref<Theme>(saved === 'light' || saved === 'dark' ? saved : 'system')

const system = matchMedia('(prefers-color-scheme: dark)')
const apply = () =>
  document.documentElement.classList.toggle('dark', theme.value === 'system' ? system.matches : theme.value === 'dark')

system.addEventListener('change', apply)
watch(theme, (t) => {
  if (t === 'system') localStorage.removeItem('theme')
  else localStorage.setItem('theme', t)
  apply()
})
