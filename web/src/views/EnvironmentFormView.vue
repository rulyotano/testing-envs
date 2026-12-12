<script setup>
// Create a new environment, or (with a name) change the services of an existing one.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api.js'

const props = defineProps({ name: { type: String, default: '' } })
const router = useRouter()
const editing = computed(() => Boolean(props.name))

const envName = ref(props.name)
const catalog = ref([])
// One row per catalog service: { selected, branch, branches, loading, error }.
const rows = reactive({})
const error = ref('')
const loading = ref(true)
const busy = ref(false)

async function loadBranches(service) {
  const row = rows[service]
  if (row.branches || row.loading) return
  row.loading = true
  row.error = ''
  try {
    row.branches = await api.listBranches(service)
    if (!row.branch) row.branch = row.branches.includes('main') ? 'main' : row.branches[0] || ''
  } catch (e) {
    row.error = e.message
  } finally {
    row.loading = false
  }
}

function toggle(service) {
  if (rows[service].selected) loadBranches(service)
}

onMounted(async () => {
  try {
    const [services, env] = await Promise.all([
      api.listServices(),
      editing.value ? api.getEnvironment(props.name) : null,
    ])
    catalog.value = services
    for (const s of services) rows[s.name] = { selected: false, branch: '', branches: null, loading: false, error: '' }
    for (const s of env?.services || []) {
      // A service removed from the catalog can't be selected again, so it drops out on save.
      if (!rows[s.name]) continue
      rows[s.name].selected = true
      rows[s.name].branch = s.branch
      loadBranches(s.name)
    }
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
})

const selected = computed(() =>
  catalog.value.filter((s) => rows[s.name]?.selected).map((s) => ({ name: s.name, branch: rows[s.name].branch })),
)
const valid = computed(() => selected.value.length > 0 && selected.value.every((s) => s.branch) && (editing.value || envName.value))

async function submit() {
  error.value = ''
  busy.value = true
  try {
    const env = editing.value
      ? await api.updateEnvironment(props.name, selected.value)
      : await api.createEnvironment(envName.value.trim(), selected.value)
    router.push(`/environments/${env.name}`)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="page-head">
    <h1>{{ editing ? `Edit ${name}` : 'New environment' }}</h1>
  </div>
  <p v-if="loading" class="muted">Loading…</p>
  <form v-else class="card form" @submit.prevent="submit">
    <label v-if="!editing">
      Name
      <input v-model="envName" required pattern="[a-z][a-z0-9]{2,29}" placeholder="demo" autofocus />
      <span class="hint">3 to 30 lowercase letters and digits, starting with a letter. It becomes the URL.</span>
    </label>

    <fieldset>
      <legend>Services and branches</legend>
      <p v-if="catalog.length === 0" class="muted">The catalog is empty. An admin adds services under Services.</p>
      <div v-for="s in catalog" :key="s.name" class="service-row">
        <label class="check">
          <input v-model="rows[s.name].selected" type="checkbox" @change="toggle(s.name)" />
          {{ s.name }}
        </label>
        <template v-if="rows[s.name].selected">
          <span v-if="rows[s.name].loading" class="muted">loading branches…</span>
          <span v-else-if="rows[s.name].error" class="error">{{ rows[s.name].error }}</span>
          <select v-else v-model="rows[s.name].branch" :aria-label="`Branch of ${s.name}`">
            <option v-for="b in rows[s.name].branches" :key="b" :value="b">{{ b }}</option>
          </select>
        </template>
      </div>
    </fieldset>

    <p class="hint">
      Deploys the latest commit of each branch. {{ editing ? 'Saving also resets the expiry to 7 days.' : 'It lasts 7 days.' }}
    </p>
    <p v-if="error" class="error">{{ error }}</p>
    <div class="actions">
      <button class="primary" type="submit" :disabled="!valid || busy">
        {{ busy ? 'Saving…' : editing ? 'Save and redeploy' : 'Create' }}
      </button>
      <RouterLink :to="editing ? `/environments/${name}` : '/environments'" class="button">Cancel</RouterLink>
    </div>
  </form>
</template>
