<script setup>
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { session, logout, isAdmin } from './api.js'

const route = useRoute()
const router = useRouter()
const signedIn = computed(() => !route.meta.public && session.user)

function signOut() {
  logout()
  router.push({ name: 'login' })
}
</script>

<template>
  <div v-if="signedIn" class="shell">
    <header class="topbar">
      <RouterLink to="/environments" class="brand">Testing environments</RouterLink>
      <div class="user">
        <span>{{ session.user.username }}</span>
        <span v-if="isAdmin()" class="role">admin</span>
        <button class="link" @click="signOut">Sign out</button>
      </div>
    </header>
    <nav class="sidenav">
      <RouterLink to="/environments" :class="{ active: route.path === '/environments' || route.name === 'details' || route.name === 'edit' }">
        Environments
      </RouterLink>
      <RouterLink to="/environments/new">New environment</RouterLink>
      <RouterLink v-if="isAdmin()" to="/services">Services</RouterLink>
    </nav>
    <main class="content">
      <RouterView />
    </main>
  </div>
  <RouterView v-else />
</template>
