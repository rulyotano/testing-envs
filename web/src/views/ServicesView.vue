<script setup>
// The service catalog. Admins only (the router and the API both check).
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api.js'
import ConfirmButton from '../components/ConfirmButton.vue'

const services = ref(null)
const error = ref('')
const form = reactive({ name: '', repo: '', image: '', editing: false })
const formError = ref('')
const busy = ref(false)

async function load() {
  try {
    services.value = await api.listServices()
    error.value = ''
  } catch (e) {
    error.value = e.message
  }
}
onMounted(load)

function edit(s) {
  Object.assign(form, { name: s.name, repo: s.repo, image: s.image, editing: true })
  formError.value = ''
}

function reset() {
  Object.assign(form, { name: '', repo: '', image: '', editing: false })
  formError.value = ''
}

async function save() {
  formError.value = ''
  busy.value = true
  try {
    await api.putService(form.name.trim(), form.repo.trim(), form.image.trim())
    reset()
    await load()
  } catch (e) {
    formError.value = e.message
  } finally {
    busy.value = false
  }
}

async function remove(name) {
  error.value = ''
  try {
    await api.deleteService(name)
    if (form.name === name) reset()
    await load()
  } catch (e) {
    error.value = e.message
  }
}
</script>

<template>
  <div class="page-head">
    <h1>Services</h1>
  </div>
  <p class="muted">
    The services users can put in an environment. Each repository needs a <code>.devops/testing-env.yaml</code> and a CI
    job that pushes an image tagged with the commit SHA.
  </p>
  <p v-if="error" class="error">{{ error }}</p>
  <p v-if="services === null && !error" class="muted">Loading…</p>
  <div v-else-if="services" class="table-wrap">
    <table>
      <thead>
        <tr><th>Name</th><th>Repository</th><th>Image</th><th></th></tr>
      </thead>
      <tbody>
        <tr v-if="services.length === 0"><td colspan="4" class="muted">None yet.</td></tr>
        <tr v-for="s in services" :key="s.name">
          <td>{{ s.name }}</td>
          <td><code>{{ s.repo }}</code></td>
          <td><code>{{ s.image }}</code></td>
          <td class="row-actions">
            <button @click="edit(s)">Edit</button>
            <ConfirmButton label="Delete" @confirm="remove(s.name)" />
          </td>
        </tr>
      </tbody>
    </table>
  </div>

  <h2>{{ form.editing ? `Edit ${form.name}` : 'Add a service' }}</h2>
  <form class="card form" @submit.prevent="save">
    <label>
      Name
      <input v-model="form.name" required pattern="[a-z][a-z0-9\-]{0,28}[a-z0-9]" :readonly="form.editing" placeholder="hello" />
    </label>
    <label>
      Git repository
      <input v-model="form.repo" required placeholder="http://localhost:3000/dev/hello.git" />
      <span class="hint">HTTP or HTTPS, without credentials.</span>
    </label>
    <label>
      Image
      <input v-model="form.image" required placeholder="localhost:5001/hello" />
      <span class="hint">Without a tag.</span>
    </label>
    <p class="hint">Environments that already include a service keep running when it changes or is deleted.</p>
    <p v-if="formError" class="error">{{ formError }}</p>
    <div class="actions">
      <button class="primary" type="submit" :disabled="busy">{{ busy ? 'Saving…' : 'Save' }}</button>
      <button v-if="form.editing" type="button" @click="reset">Cancel</button>
    </div>
  </form>
</template>
