<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

interface Endpoint { method: string; path: string; operation: any }
const spec = ref<any>(null)
const loading = ref(true)
const error = ref('')
const filter = ref('')
const selected = ref<Endpoint | null>(null)
const pathValues = ref<Record<string, string>>({})
const queryValues = ref<Record<string, string>>({})
const bodyText = ref('')
const responseText = ref('')
const responseStatus = ref('')
const sending = ref(false)
const auth = useAuthStore()
const ui = useUiStore()

const endpoints = computed<Endpoint[]>(() => {
  if (!spec.value?.paths) return []
  const list: Endpoint[] = []
  for (const [path, item] of Object.entries<any>(spec.value.paths)) {
    for (const method of ['get', 'post', 'put', 'patch', 'delete']) {
      if (item[method]) list.push({ method: method.toUpperCase(), path, operation: item[method] })
    }
  }
  const q = filter.value.trim().toLowerCase()
  return list.filter((e) => !q || `${e.method} ${e.path} ${e.operation.summary || ''} ${(e.operation.tags || []).join(' ')}`.toLowerCase().includes(q))
})
const pathParams = computed<string[]>(() => {
  if (!selected.value) return []
  return Array.from(selected.value.path.matchAll(/\{([^}]+)\}/g)).map((m) => m[1])
})
const queryParams = computed<any[]>(() => (selected.value?.operation.parameters || []).filter((p: any) => p.in === 'query'))
const requestBody = computed<any>(() => selected.value?.operation.requestBody || null)
const destructive = computed(() => selected.value ? !['GET', 'HEAD'].includes(selected.value.method) : false)

function selectEndpoint(ep: Endpoint) {
  selected.value = ep
  pathValues.value = {}
  queryValues.value = {}
  responseText.value = ''
  responseStatus.value = ''
  for (const name of Array.from(ep.path.matchAll(/\{([^}]+)\}/g)).map((m) => m[1])) pathValues.value[name] = ''
  for (const param of (ep.operation.parameters || []).filter((p: any) => p.in === 'query')) queryValues.value[param.name] = ''
  bodyText.value = ep.operation.requestBody ? '{}' : ''
}
async function execute() {
  if (!selected.value) return
  if (destructive.value) {
    const ok = await ui.confirm({ title: `${selected.value.method} ${selected.value.path}`, message: `Send this ${selected.value.method} request to the control plane?`, resource: selected.value.path, impact: 'Requests execute with your current session and normal backend authorization/CSRF checks. Mutating requests can change or delete resources.', danger: selected.value.method === 'DELETE', confirmLabel: 'Send request' })
    if (!ok) return
  }
  sending.value = true; responseText.value = ''; responseStatus.value = ''
  try {
    let path = selected.value.path
    for (const [k, v] of Object.entries(pathValues.value)) path = path.replace(`{${k}}`, encodeURIComponent(v))
    const query: Record<string, string> = {}
    for (const [k, v] of Object.entries(queryValues.value)) if (v) query[k] = v
    let body: any = undefined
    if (bodyText.value.trim()) {
      try { body = JSON.parse(bodyText.value) } catch { responseText.value = 'Request body is not valid JSON'; return }
    }
    const data = await api.send<any>(selected.value.method, path, { query, body })
    responseStatus.value = 'Success'
    responseText.value = typeof data === 'string' ? data : JSON.stringify(data ?? {}, null, 2)
  } catch (err) {
    responseStatus.value = 'Error'
    responseText.value = errorMessage(err)
  } finally { sending.value = false }
}
function prefillBody() {
  const schema = requestBody.value?.content?.['application/json']?.schema
  const title = schema?.title || schema?.$ref?.split('/').pop() || 'request'
  const example: Record<string, any> = {}
  const props = schema?.properties || {}
  for (const [k, v] of Object.entries<any>(props)) {
    if (v.type === 'array') example[k] = []
    else if (v.type === 'boolean') example[k] = false
    else if (v.type === 'integer' || v.type === 'number') example[k] = 0
    else example[k] = ''
  }
  bodyText.value = JSON.stringify(Object.keys(example).length ? example : { _schema: title }, null, 2)
}
onMounted(async () => {
  loading.value = true
  try { spec.value = await api.get<any>('/api/v1/openapi.json') } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
})
</script>

<template>
  <div>
    <div class="page-header"><div><h1>API explorer</h1><div class="page-subtitle">OpenAPI 3.1 discovery and authenticated request console. Uses the same session/CSRF and backend authorization as every client; no request auto-executes.</div></div><span v-if="spec" class="badge badge-info">OpenAPI {{ spec.info?.version }}</span></div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !spec" :rows="5" />
    <div v-else-if="spec" class="grid grid-2">
      <div class="card">
        <div class="table-toolbar"><input v-model="filter" class="input input-sm" placeholder="Filter endpoints, tags, summaries" aria-label="Filter endpoints" /><span class="small muted">{{ endpoints.length }} endpoint(s)</span></div>
        <div class="endpoint-list">
          <button v-for="ep in endpoints" :key="ep.method + ep.path" type="button" class="endpoint-item" :class="{ active: selected?.method === ep.method && selected?.path === ep.path }" @click="selectEndpoint(ep)">
            <span class="method-badge" :class="`method-${ep.method.toLowerCase()}`">{{ ep.method }}</span>
            <span class="spacer"><span class="mono small">{{ ep.path }}</span><span class="small muted block">{{ ep.operation.summary }}</span></span>
          </button>
        </div>
      </div>
      <div class="card">
        <div v-if="!selected" class="empty-state">Select an endpoint to view documentation and build a request.</div>
        <template v-else>
          <div class="card-header"><div class="row"><span class="method-badge" :class="`method-${selected.method.toLowerCase()}`">{{ selected.method }}</span><h2 class="mono">{{ selected.path }}</h2></div><AppBadge :tone="destructive ? 'warning' : 'success'" :label="destructive ? 'Mutating' : 'Read-only'" /></div>
          <div class="card-body stack-sm">
            <p>{{ selected.operation.summary }}</p>
            <div class="small muted">Operation ID: <span class="mono">{{ selected.operation.operationId }}</span> · Tags: {{ (selected.operation.tags || []).join(', ') }}</div>
            <div class="small muted">Security: {{ JSON.stringify(selected.operation.security) }} · Your session permissions: {{ auth.permissions.length }}</div>
            <div v-if="pathParams.length" class="form-grid">
              <div v-for="p in pathParams" :key="p" class="form-field"><label :for="`path-${p}`">Path: {{ p }}</label><input :id="`path-${p}`" v-model="pathValues[p]" class="input mono" /></div>
            </div>
            <div v-if="queryParams.length" class="form-grid">
              <div v-for="p in queryParams" :key="p.name" class="form-field"><label :for="`query-${p.name}`">Query: {{ p.name }}</label><input :id="`query-${p.name}`" v-model="queryValues[p.name]" class="input" /></div>
            </div>
            <div v-if="requestBody" class="form-field"><div class="row-between"><label for="api-body">Request body (JSON)</label><button type="button" class="link-button small" @click="prefillBody">Prefill empty fields from schema</button></div><textarea id="api-body" v-model="bodyText" class="textarea mono" rows="9" /></div>
            <div class="row"><button type="button" class="btn btn-primary" :disabled="sending" @click="execute">{{ sending ? 'Sending…' : (destructive ? 'Review & send' : 'Send request') }}</button><span v-if="destructive" class="small muted">Mutating requests require confirmation and normal CSRF/authorization checks.</span></div>
            <div v-if="responseStatus"><div class="row-between"><h3>Response</h3><AppBadge :tone="responseStatus === 'Success' ? 'success' : 'danger'" :label="responseStatus" /></div><pre class="code-block mt-2">{{ responseText }}</pre></div>
            <details><summary class="small muted">Operation schema / metadata</summary><pre class="code-block mt-2">{{ JSON.stringify(selected.operation, null, 2) }}</pre></details>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.endpoint-list { max-height: 70vh; overflow-y: auto; padding: 6px; }
.endpoint-item { display: flex; align-items: flex-start; gap: 8px; width: 100%; border: 0; background: transparent; padding: 7px 8px; border-radius: 7px; text-align: left; cursor: pointer; }
.endpoint-item:hover, .endpoint-item.active { background: var(--color-primary-soft); }
.method-badge { display: inline-block; min-width: 48px; text-align: center; padding: 2px 6px; border-radius: 5px; font-size: 10.5px; font-weight: 700; color: #fff; background: #64748b; flex: 0 0 auto; }
.method-get { background: #175cd3; } .method-post { background: #0e7a4f; } .method-put { background: #9a5b00; } .method-patch { background: #7c3aed; } .method-delete { background: #b42318; }
.block { display: block; }
</style>