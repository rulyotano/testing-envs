<script setup>
import { ref, watch } from 'vue'
import { api } from '../api.js'
import { usePolling } from '../poll.js'
import { formatDate, relative } from '../format.js'
import StatusBadge from '../components/StatusBadge.vue'

const MINE_KEY = 'testing-envs-mine'
function readMine() {
  try {
    return localStorage.getItem(MINE_KEY) === '1'
  } catch {
    return false
  }
}

const envs = ref(null)
const error = ref('')
const mine = ref(readMine())

const refresh = usePolling(async () => {
  try {
    envs.value = await api.listEnvironments(mine.value)
    error.value = ''
  } catch (e) {
    error.value = e.message
  }
})

watch(mine, (value) => {
  try {
    localStorage.setItem(MINE_KEY, value ? '1' : '0')
  } catch {
    // Not remembered; fine.
  }
  envs.value = null
  refresh()
})
</script>

<template>
  <div class="page-head">
    <h1>Environments</h1>
    <label class="check"><input v-model="mine" type="checkbox" /> Only mine</label>
    <RouterLink to="/environments/new" class="button primary">New environment</RouterLink>
  </div>
  <p v-if="error" class="error">{{ error }}</p>
  <p v-if="envs === null && !error" class="muted">Loading…</p>
  <p v-else-if="envs && envs.length === 0" class="muted">
    No environments yet. <RouterLink to="/environments/new">Create one</RouterLink>.
  </p>
  <div v-else-if="envs" class="table-wrap">
    <table>
      <thead>
        <tr><th>Name</th><th>Status</th><th>Owner</th><th>Services</th><th>Expires</th><th>URL</th></tr>
      </thead>
      <tbody>
        <tr v-for="env in envs" :key="env.name">
          <td><RouterLink :to="`/environments/${env.name}`">{{ env.name }}</RouterLink></td>
          <td><StatusBadge :status="env.status" /></td>
          <td>{{ env.owner || '—' }}</td>
          <td>{{ env.services.map((s) => s.name).join(', ') || '—' }}</td>
          <td :title="formatDate(env.expiresAt)">{{ relative(env.expiresAt) || '—' }}</td>
          <td><a v-if="env.status !== 'Deleting'" :href="env.url" target="_blank" rel="noopener">{{ env.url }}</a></td>
        </tr>
      </tbody>
    </table>
  </div>
  <p class="muted small">Refreshes every 10 seconds.</p>
</template>
