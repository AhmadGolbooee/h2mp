<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AuditEvent } from '@/api/types'
import AppTable from '@/components/ui/AppTable.vue'
import type { TableColumn } from '@/components/ui/AppTable.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppPagination from '@/components/ui/AppPagination.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSavedViews from '@/components/ui/AppSavedViews.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { downloadBlob } from '@/utils/csv'
import { formatDateTime, titleCase } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const events = ref<AuditEvent[]>([])
const loading = ref(true)
const error = ref('')
const nextCursor = ref('')
const cursorStack = ref<string[]>([])
const filters = ref({ actor_type: '', actor_id: '', action: '', resource_type: '', resource_id: '', outcome: '', from: '', to: '' })
const limit = ref(50)
const columns: TableColumn[] = [
  { key: 'ts', label: 'Time' },
  { key: 'action', label: 'Action' },
  { key: 'actor', label: 'Actor' },
  { key: 'resource', label: 'Resource' },
  { key: 'outcome', label: 'Outcome' },
  { key: 'ip', label: 'IP' },
  { key: 'details', label: 'Details', align: 'right' },
]
const detailsOpen = ref(false)
const detailsTarget = ref<AuditEvent | null>(null)
const verifyOpen = ref(false)
const verifyText = ref('')
const verifying = ref(false)

function query(): Record<string, string> {
  const q: Record<string, string> = { limit: String(limit.value) }
  for (const [k, v] of Object.entries(filters.value)) {
    if (!v) continue
    q[k] = k === 'from' || k === 'to' ? new Date(v).toISOString() : v
  }
  return q
}
async function load(cursor = '') {
  loading.value = true; error.value = ''
  try {
    const resp = await api.get<{ items: AuditEvent[]; next_cursor?: string }>('/audit-events', { query: { ...query(), cursor } })
    events.value = resp.items || []; nextCursor.value = resp.next_cursor || ''
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function applyFilters() { cursorStack.value = []; load() }
function resetFilters() { filters.value = { actor_type: '', actor_id: '', action: '', resource_type: '', resource_id: '', outcome: '', from: '', to: '' }; applyFilters() }
function nextPage() { if (!nextCursor.value) return; cursorStack.value.push(nextCursor.value); load(nextCursor.value) }
function prevPage() { cursorStack.value.pop(); load(cursorStack.value[cursorStack.value.length - 1] || '') }
function applySavedView(view: { filters: Record<string, any>; page_size: number }) { filters.value = { ...filters.value, ...view.filters }; if (view.page_size) limit.value = view.page_size; applyFilters() }
function openDetails(ev: AuditEvent) { detailsTarget.value = ev; detailsOpen.value = true }
async function verifyChain() {
  verifying.value = true; verifyOpen.value = true; verifyText.value = ''
  try {
    const result = await api.get<any>('/audit-events/verify')
    verifyText.value = result.valid ? 'Audit hash chain verified successfully; sequence and hashes are intact.' : 'Audit chain validation failed.'
  } catch (err) { verifyText.value = errorMessage(err) } finally { verifying.value = false }
}
function exportCurrent() {
  const blob = new Blob([JSON.stringify({ items: events.value }, null, 2)], { type: 'application/json' })
  downloadBlob(blob, 'audit-events.json')
  ui.success('Current audit page exported')
}
function actorLabel(ev: AuditEvent) { return `${titleCase(ev.actor_type)}${ev.actor_id ? ' · ' + ev.actor_id.slice(0, 8) : ''}` }
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Audit & events</h1><div class="page-subtitle">Immutable, hash-chained audit events. Metadata is redacted by the backend; secrets never appear here.</div></div>
      <div class="row"><button v-if="auth.can('audit:read')" type="button" class="btn" :disabled="verifying" @click="verifyChain">Verify chain</button><button type="button" class="btn" @click="exportCurrent">Export page JSON</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card">
      <div class="table-toolbar">
        <select v-model="filters.actor_type" class="select select-sm" aria-label="Actor type filter" @change="applyFilters"><option value="">Any actor type</option><option value="admin">Admin</option><option value="system">System</option><option value="api_key">API key</option><option value="agent">Agent</option><option value="authd">Authd</option></select>
        <input v-model="filters.action" class="input input-sm" placeholder="Action" aria-label="Action filter" />
        <input v-model="filters.resource_type" class="input input-sm" placeholder="Resource type" aria-label="Resource type filter" />
        <select v-model="filters.outcome" class="select select-sm" aria-label="Outcome filter" @change="applyFilters"><option value="">Any outcome</option><option value="success">Success</option><option value="failure">Failure</option><option value="denied">Denied</option></select>
        <input v-model="filters.from" type="datetime-local" class="input input-sm" aria-label="From time" />
        <input v-model="filters.to" type="datetime-local" class="input input-sm" aria-label="To time" />
        <button type="button" class="btn btn-sm" @click="applyFilters">Apply</button>
        <button type="button" class="btn btn-sm" @click="resetFilters">Reset</button>
        <span class="spacer" />
        <AppSavedViews resource="audit" :filters="filters" :columns="columns.map((c) => c.key)" sort="" :page-size="limit" @apply="applySavedView" />
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(cursorStack[cursorStack.length - 1] || '')">Refresh</button>
      </div>
      <AppTable :columns="columns" :rows="events" :loading="loading" empty-text="No audit events match the filters">
        <template #cell-ts="{ row }"><span class="small">{{ formatDateTime(row.ts) }}</span></template>
        <template #cell-action="{ row }"><span class="mono small">{{ row.action }}</span></template>
        <template #cell-actor="{ row }"><span class="small">{{ actorLabel(row) }}</span></template>
        <template #cell-resource="{ row }"><span class="small">{{ row.resource_type }} <span v-if="row.resource_id" class="mono">{{ row.resource_id.slice(0, 8) }}</span></span></template>
        <template #cell-outcome="{ row }"><AppBadge :status="row.outcome" :tone="row.outcome === 'success' ? 'success' : 'danger'" /></template>
        <template #cell-ip="{ row }"><span class="mono small">{{ row.ip || '—' }}</span></template>
        <template #cell-details="{ row }"><button type="button" class="btn btn-sm" @click="openDetails(row)">View</button></template>
      </AppTable>
      <AppPagination :has-prev="cursorStack.length > 0" :has-next="!!nextCursor" :info="`${events.length} event(s)`" :loading="loading" @prev="prevPage" @next="nextPage" />
    </div>

    <AppModal :open="detailsOpen" title="Audit event detail" size="lg" @close="detailsOpen = false">
      <div v-if="detailsTarget" class="stack-sm">
        <dl class="kv-list">
          <dt>Event ID</dt><dd class="mono">{{ detailsTarget.id }}</dd>
          <dt>Time</dt><dd>{{ formatDateTime(detailsTarget.ts) }}</dd>
          <dt>Action</dt><dd class="mono">{{ detailsTarget.action }}</dd>
          <dt>Actor</dt><dd>{{ detailsTarget.actor_type }} {{ detailsTarget.actor_id }}</dd>
          <dt>Resource</dt><dd>{{ detailsTarget.resource_type }} {{ detailsTarget.resource_id }}</dd>
          <dt>Outcome</dt><dd><AppBadge :status="detailsTarget.outcome" :tone="detailsTarget.outcome === 'success' ? 'success' : 'danger'" /></dd>
          <dt>Request ID</dt><dd class="mono">{{ detailsTarget.request_id || '—' }}</dd>
          <dt>Chain sequence</dt><dd>{{ detailsTarget.chain_seq }}</dd>
        </dl>
        <pre class="code-block">{{ JSON.stringify(detailsTarget.metadata || {}, null, 2) }}</pre>
      </div>
      <template #footer><button type="button" class="btn" @click="detailsOpen = false">Close</button></template>
    </AppModal>

    <AppModal :open="verifyOpen" title="Audit chain verification" size="sm" @close="verifyOpen = false">
      <div v-if="verifying" class="small muted">Verifying hash chain…</div>
      <div v-else class="alert-banner" :class="{ danger: !verifyText.startsWith('Audit hash chain verified') }">{{ verifyText }}</div>
      <template #footer><button type="button" class="btn" @click="verifyOpen = false">Close</button></template>
    </AppModal>
  </div>
</template>