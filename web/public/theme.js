// Runs before the page is drawn, so that a dark theme never flashes light.
const theme = localStorage.getItem('theme')
document.documentElement.classList.toggle('dark', theme ? theme === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches)
