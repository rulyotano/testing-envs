import { createRouter, createWebHistory } from 'vue-router'
import { session, loadUser, isAdmin } from './api.js'
import LoginView from './views/LoginView.vue'
import EnvironmentsView from './views/EnvironmentsView.vue'
import EnvironmentFormView from './views/EnvironmentFormView.vue'
import EnvironmentDetailsView from './views/EnvironmentDetailsView.vue'
import ServicesView from './views/ServicesView.vue'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', name: 'login', component: LoginView, meta: { public: true } },
    { path: '/', redirect: '/environments' },
    { path: '/environments', name: 'environments', component: EnvironmentsView },
    { path: '/environments/new', name: 'create', component: EnvironmentFormView },
    { path: '/environments/:name', name: 'details', component: EnvironmentDetailsView, props: true },
    { path: '/environments/:name/edit', name: 'edit', component: EnvironmentFormView, props: true },
    { path: '/services', name: 'services', component: ServicesView, meta: { admin: true } },
    { path: '/:pathMatch(.*)*', redirect: '/environments' },
  ],
})

router.beforeEach(async (to) => {
  if (to.meta.public) return true
  if (!session.token) return { name: 'login', query: { next: to.fullPath } }
  if (!session.user) {
    try {
      await loadUser()
    } catch {
      return { name: 'login', query: { next: to.fullPath } }
    }
  }
  if (to.meta.admin && !isAdmin()) return { name: 'environments' }
  return true
})

export default router
