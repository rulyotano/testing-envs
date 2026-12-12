import { createApp } from 'vue'
import App from './App.vue'
import router from './router.js'
import { setUnauthenticatedHandler } from './api.js'
import './style.css'

setUnauthenticatedHandler(() => {
  const current = router.currentRoute.value
  if (current.name !== 'login') router.push({ name: 'login', query: { next: current.fullPath } })
})

createApp(App).use(router).mount('#app')
