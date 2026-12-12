// A thin wrapper around fetch for the API. See internal/presentation/openapi.yaml.
import { reactive } from 'vue'

const TOKEN_KEY = 'testing-envs-token'

function readToken() {
  try {
    return localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

function writeToken(token) {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {
    // Storage blocked: the session lasts until the tab closes.
  }
}

// The signed-in user. `user` is null until /me answers.
export const session = reactive({ token: readToken(), user: null })

// An API error, carrying the HTTP status and the API's error code.
export class ApiError extends Error {
  constructor(status, code, message) {
    // API messages start in lowercase ("environment already exists: demo").
    super(message ? message[0].toUpperCase() + message.slice(1) : message)
    this.status = status
    this.code = code
  }
}

let onUnauthenticated = () => {}

// Called when the token is rejected, so the app can go to the login page.
export function setUnauthenticatedHandler(fn) {
  onUnauthenticated = fn
}

export async function request(method, path, body) {
  const headers = {}
  if (session.token) headers.Authorization = `Bearer ${session.token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'NETWORK', 'The API cannot be reached.')
  }
  if (res.status === 204 || res.status === 202) return null
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const err = new ApiError(res.status, data?.code || 'UNKNOWN', data?.error || res.statusText)
    if (res.status === 401 && path !== '/login') {
      logout()
      onUnauthenticated()
    }
    throw err
  }
  return data
}

export async function login(username, password) {
  const { token } = await request('POST', '/login', { username, password })
  session.token = token
  writeToken(token)
  await loadUser()
}

export async function loadUser() {
  session.user = await request('GET', '/me')
  return session.user
}

export function logout() {
  session.token = ''
  session.user = null
  writeToken('')
}

export const isAdmin = () => session.user?.role === 'admin'

export const api = {
  listEnvironments: (mine) => request('GET', `/environments${mine ? '?owner=me' : ''}`),
  getEnvironment: (name) => request('GET', `/environments/${encodeURIComponent(name)}`),
  createEnvironment: (name, services) => request('POST', '/environments', { name, services }),
  updateEnvironment: (name, services) =>
    request('PUT', `/environments/${encodeURIComponent(name)}`, { services }),
  deleteEnvironment: (name) => request('DELETE', `/environments/${encodeURIComponent(name)}`),
  listServices: () => request('GET', '/services'),
  listBranches: (name) => request('GET', `/services/${encodeURIComponent(name)}/branches`),
  putService: (name, repo, image) =>
    request('PUT', `/services/${encodeURIComponent(name)}`, { repo, image }),
  deleteService: (name) => request('DELETE', `/services/${encodeURIComponent(name)}`),
}
