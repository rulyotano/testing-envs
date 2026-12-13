<script setup>
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, session, isAdmin } from '../api.js'
import { usePolling } from '../poll.js'
import { formatDate, relative, shortCommit } from '../format.js'
import StatusBadge from '../components/StatusBadge.vue'
import ConfirmButton from '../components/ConfirmButton.vue'

const props = defineProps({ name: { type: String, required: true } })
const router = useRouter()
const argocd = import.meta.env.VITE_ARGOCD_URL

const env = ref(null)
const gone = ref(false)
const error = ref('')
const actionError = ref('')
const notice = ref('')
const busy = ref(false)

const refresh = usePolling(async () => {
  if (gone.value) return
  try {
    env.value = await api.getEnvironment(props.name)
    error.value = ''
  } catch (e) {
    if (e.status === 404) gone.value = true
    else error.value = e.message
  }
})

const canChange = computed(
  () => env.value && env.value.status !== 'Deleting' && (isAdmin() || env.value.owner === session.user?.username),
)

async function act(fn, done) {
  actionError.value = ''
  notice.value = ''
  busy.value = true
  try {
    await fn()
    notice.value = done
    await refresh()
  } catch (e) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

const redeploy = () =>
  act(
    () => api.updateEnvironment(props.name, env.value.services.map(({ name, branch }) => ({ name, branch }))),
    'Redeploying the latest commits. The expiry is reset to 7 days.',
  )

const remove = () =>
  act(async () => {
    await api.deleteEnvironment(props.name)
  }, 'Deleting. It disappears once the cluster is clean.')
</script>

<template>
  <div class="page-head">
    <h1>{{ name }}</h1>
    <StatusBadge v-if="env && !gone" :status="env.status" />
  </div>

  <div v-if="gone" class="card">
    <p>This environment does not exist{{ env ? ' any more' : '' }}.</p>
    <button @click="router.push('/environments')">Back to environments</button>
  </div>
  <template v-else>
    <p v-if="error" class="error">{{ error }}</p>
    <p v-if="!env && !error" class="muted">Loading…</p>
    <template v-if="env">
      <dl class="card facts">
        <dt>URL</dt>
        <dd>
          <a v-if="env.status !== 'Deleting'" :href="env.url" target="_blank" rel="noopener">{{ env.url }}</a>
          <span v-else>—</span>
        </dd>
        <dt>Owner</dt>
        <dd>{{ env.owner || '—' }}</dd>
        <dt>Created</dt>
        <dd>{{ formatDate(env.createdAt) }}</dd>
        <dt>Expires</dt>
        <dd>{{ formatDate(env.expiresAt) }} <span class="muted">{{ relative(env.expiresAt) }}</span></dd>
      </dl>

      <div v-if="canChange" class="actions">
        <button :disabled="busy" @click="redeploy">Redeploy</button>
        <RouterLink :to="`/environments/${name}/edit`" class="button">Edit</RouterLink>
        <ConfirmButton label="Delete" :busy="busy" @confirm="remove" />
      </div>
      <p v-if="notice" class="notice">{{ notice }}</p>
      <p v-if="actionError" class="error">{{ actionError }}</p>

      <h2>Services</h2>
      <p v-if="env.services.length === 0" class="muted">None.</p>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr><th>Service</th><th>Branch</th><th>Commit</th><th>Status</th><th>URL</th><th>Message</th></tr>
          </thead>
          <tbody>
            <tr v-for="s in env.services" :key="s.name">
              <td>{{ s.name }}</td>
              <td>{{ s.branch }}</td>
              <td><code :title="s.commit">{{ shortCommit(s.commit) }}</code></td>
              <td><StatusBadge :status="s.status" /></td>
              <td>
                <a v-if="s.url" :href="s.url" target="_blank" rel="noopener">{{ s.url }}</a>
                <span v-else class="muted" title="Created before services had their own address; redeploy to add one">—</span>
              </td>
              <td>{{ s.message || '' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="muted small">
        Refreshes every 10 seconds.
        <template v-if="argocd">
          Argo CD shows more:
          <a :href="`${argocd}/applications/argocd/env-${name}`" target="_blank" rel="noopener">open in Argo CD</a>.
        </template>
      </p>
    </template>
  </template>
</template>
