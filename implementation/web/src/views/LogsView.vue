<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { LogEntry } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useUiStore } from '@/stores/ui'
import { formatDateTime } from '@/utils/format'

const ui = useUiStore()
const entries = ref<LogEntry[]>([])
const total = ref(0)
const loading = ref(true)
const error = ref('')
const filters = ref({ level: '', q: '', from: '', to: '' })
const limit = ref(100)
const offset = ref(0)
const autoRefresh = ref(false)
const lastUpdated = ref('')
let timer: ReturnType<typeof setInterval> | null = null

async function load() {
  loading.value = true; error.value = ''
  try {
    const query: Record<string, string | number> = { limit: limit.value, offset: offset.value }
    for (const [k, v] of Object.entries(filters.value)) if (v) query[k] = k === 'from' || k === 'to' ? new Date(v).toISOString() : v
    const resp = await api.get<{ items: LogEntry[]; total: number }>('/system/logs', { query })
    entries.value = resp.items || []; total.value = resp.total || 0; lastUpdated.value = new Date().toISOString()
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function applyFilters() { offset.value = 0; load() }
function nextPage() { if (offset.value + limit.value >= total.value) return; offset.value += limit.value; load() }
function prevPage() { offset.value = Math.max(0, offset.value - limit.value); load() }
function toggleAutoRefresh() {
  autoRefresh.value = !autoRefresh.value
  if (autoRefresh.value) timer = setInterval(load, 10000)
  else if (timer) { clearInterval(timer); timer = null }
}
function copyEntry(entry: LogEntry) { navigator.clipboard?.writeText(JSON.stringify(entry, null, 2)).then(() => ui.success('Log entry copied')).catch(() => ui.info('Copy unavailable')) }
onMounted(load)
onBeforeUnmount(() => { if (timer) clearInterval(timer) })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Log viewer</h1><div class="page-subtitle">Bounded, redacted, in-process log ring. No filesystem access; secrets and token-bearing paths are redacted by the backend.</div></div>
      <div class="row"><button type="button" class="btn" :class="{ 'btn-primary': autoRefresh }" @click="toggleAutoRefresh">{{ autoRefresh ? 'Auto-refresh on' : 'Auto-refresh off' }}</button><button type="button" class="btn" :disabled="loading" @click="load">Refresh</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card mb-4"><div class="card-body filter-bar">
      <div class="form-field"><label for="log-level">Level</label><select id="log-level" v-model="filters.level" class="select select-sm"><option value="">All levels</option><option value="info">Info</option><option value="warn">Warn</option><option value="error">Error</option></select></div>
      <div class="form-field"><label for="log-q">Search</label><input id="log-q" v-model="filters.q" class="input input-sm" placeholder="message or field text" /></div>
      <div class="form-field"><label for="log-from">From</label><input id="log-from" v-model="filters.from" type="datetime-local" class="input input-sm" /></div>
      <div class="form-field"><label for="log-to">To</label><input id="log-to" v-model="filters.to" type="datetime-local" class="input input-sm" /></div>
      <div class="form-field"><label for="log-limit">Limit</label><select id="log-limit" v-model.number="limit" class="select select-sm"><option :value="50">50</option><option :value="100">100</option><option :value="250">250</option><option :value="500">500</option></select></div>
      <button type="button" class="btn btn-sm btn-primary" @click="applyFilters">Apply</button>
    </div></div>
    <AppSkeleton v-if="loading && entries.length === 0" :rows="5" />
    <div v-else class="card">
      <div class="table-toolbar"><span class="small muted">{{ total }} matching entries · showing offset {{ offset }} · last updated {{ lastUpdated ? formatDateTime(lastUpdated) : '—' }}</span><span class="spacer" /><span class="badge badge-neutral">bounded process-local ring</span></div>
      <div class="table-wrap"><table class="table"><thead><tr><th>Time</th><th>Level</th><th>Message</th><th>Fields</th><th></th></tr></thead><tbody>
        <tr v-for="(entry, idx) in entries" :key="idx">
          <td class="small">{{ formatDateTime(entry.time) }}</td>
          <td><AppBadge :status="entry.level" :tone="entry.level === 'error' ? 'danger' : entry.level === 'warn' ? 'warning' : 'info'" /></td>
          <td>{{ entry.message }}</td>
          <td class="mono small">{{ JSON.stringify(entry.fields || {}) }}</td>
          <td><button type="button" class="btn btn-sm" @click="copyEntry(entry)">Copy</button></td>
        </tr>
        <tr v-if="entries.length === 0"><td colspan="5" class="table-empty">No log entries match the filters</td></tr>
      </tbody></table></div>
      <div class="table-footer"><span class="pagination-info">Offset {{ offset }} of {{ total }}</span><div class="pagination"><button type="button" class="btn btn-sm" :disabled="offset === 0 || loading" @click="prevPage">Previous</button><button type="button" class="btn btn-sm" :disabled="offset + limit >= total || loading" @click="nextPage">Next</button></div></div>
    </div>
  </div>
</template>