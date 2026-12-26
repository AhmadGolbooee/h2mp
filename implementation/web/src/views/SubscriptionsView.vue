<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { ClientUser, Subscription, SubscriptionAnalytics } from '@/api/types'
import AppTable from '@/components/ui/AppTable.vue'
import type { TableColumn } from '@/components/ui/AppTable.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppPagination from '@/components/ui/AppPagination.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSavedViews from '@/components/ui/AppSavedViews.vue'
import AppLineChart from '@/components/ui/AppLineChart.vue'
import AppBarChart from '@/components/ui/AppBarChart.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDate, formatNumber, formatRelative } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const tab = ref<'list' | 'analytics'>('list')
const subs = ref<Subscription[]>([])
const users = ref<ClientUser[]>([])
const loading = ref(true)
const error = ref('')
const nextCursor = ref('')
const cursorStack = ref<string[]>([])
const filters = ref({ status: '', user_id: '' })
const limit = ref(50)
const selected = ref<string[]>([])
const columns: TableColumn[] = [
  { key: 'token_prefix', label: 'Token prefix' },
  { key: 'username', label: 'User' },
  { key: 'status', label: 'Status' },
  { key: 'formats', label: 'Formats' },
  { key: 'max_concurrent_connections', label: 'Conn limit', align: 'right' },
  { key: 'expires_at', label: 'Expires' },
  { key: 'fetch_count', label: 'Fetches', align: 'right' },
  { key: 'last_fetched_at', label: 'Last fetched' },
  { key: 'actions', label: 'Actions', align: 'right' },
]

const allFormats = ['uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo']
const nativeFormats = ['xray', 'xray-fragment', 'singbox-full', 'singbox-full-fragment', 'mihomo']
const nativeLabels: Record<string, string> = {
  xray: 'Xray JSON — Normal',
  'xray-fragment': 'Xray JSON — Fragment',
  'singbox-full': 'sing-box JSON — Normal',
  'singbox-full-fragment': 'sing-box JSON — Fragment',
  mihomo: 'Mihomo YAML (complete)',
}
const createOpen = ref(false)
const createForm = ref({ user_id: '', formats: [...allFormats], expires_at: '', max_concurrent_connections: 0 })
const createError = ref('')
const saving = ref(false)
const secretOpen = ref(false)
const secretValue = ref('')
const secretUrl = ref('')
const secretPaths = ref<Record<string, string>>({})
const secretTitle = ref('')

const bulkOpen = ref(false)
const bulkAction = ref('rotate')
const bulkExpires = ref('')
const bulkPreview = ref<any>(null)
const bulkBusy = ref(false)

const analytics = ref<SubscriptionAnalytics | null>(null)
const analyticsLoading = ref(false)
const analyticsRange = ref('30d')

const analyticsSeries = computed(() => {
  const s = analytics.value
  if (!s) return []
  return [
    { name: 'Success', tone: 'primary' as const, points: s.series.map((p) => ({ label: formatDate(p.bucket_start), value: p.success })) },
    { name: 'Denied', tone: 'secondary' as const, points: s.series.map((p) => ({ label: formatDate(p.bucket_start), value: p.denied })) },
  ]
})
const formatItems = computed(() => Object.entries(analytics.value?.by_format || {}).map(([label, value]) => ({ label, value })))

function username(id: string) { return users.value.find((u) => u.id === id)?.username || id.slice(0, 8) }
function absoluteUrl(path: string) { return typeof window !== 'undefined' && window.location ? window.location.origin + path : path }
function copySecret() { navigator.clipboard?.writeText(secretValue.value).then(() => ui.success('Token copied')).catch(() => ui.info('Copy unavailable')) }
function copyText(value: string, label: string) { navigator.clipboard?.writeText(value).then(() => ui.success(`${label} copied`)).catch(() => ui.info('Copy unavailable')) }
function copyNativeUrls() {
  const lines = nativeFormats.filter((f) => secretPaths.value[f]).map((f) => `${nativeLabels[f]}: ${absoluteUrl(secretPaths.value[f])}`)
  if (lines.length === 0) return
  copyText(lines.join('\n'), 'Native subscription URLs')
}

async function load(cursor = '') {
  loading.value = true; error.value = ''
  try {
    const resp = await api.get<{ items: Subscription[]; next_cursor?: string }>('/subscriptions', { query: { limit: limit.value, cursor, status: filters.value.status, user_id: filters.value.user_id } })
    subs.value = resp.items || []
    nextCursor.value = resp.next_cursor || ''
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadUsers() {
  try { users.value = (await api.get<{ items: ClientUser[] }>('/users', { query: { limit: 200 } })).items || [] } catch { users.value = [] }
}
async function loadAnalytics() {
  analyticsLoading.value = true
  try {
    const query: Record<string, string> = {}
    if (analyticsRange.value !== 'all') {
      const days = analyticsRange.value === '7d' ? 7 : analyticsRange.value === '30d' ? 30 : 90
      query.from = new Date(Date.now() - days * 86400000).toISOString()
      query.to = new Date().toISOString()
    }
    analytics.value = await api.get<SubscriptionAnalytics>('/subscriptions/analytics', { query })
  } catch (err) { ui.error('Unable to load subscription analytics', errorMessage(err)) } finally { analyticsLoading.value = false }
}
function applyFilters() { cursorStack.value = []; load() }
function resetFilters() { filters.value = { status: '', user_id: '' }; applyFilters() }
function nextPage() { if (!nextCursor.value) return; cursorStack.value.push(nextCursor.value); load(nextCursor.value) }
function prevPage() { cursorStack.value.pop(); load(cursorStack.value[cursorStack.value.length - 1] || '') }
function applySavedView(view: { filters: Record<string, any>; sort: string; page_size: number }) {
  filters.value = { status: view.filters.status || '', user_id: view.filters.user_id || '' }
  if (view.page_size) limit.value = view.page_size
  applyFilters()
}
function openCreate() {
  createError.value = ''
  createForm.value = { user_id: '', formats: [...allFormats], expires_at: '', max_concurrent_connections: 0 }
  createOpen.value = true
}
async function createSubscription() {
  createError.value = ''
  if (!createForm.value.user_id) { createError.value = 'Select a user'; return }
  saving.value = true
  try {
    const limit = Number(createForm.value.max_concurrent_connections)
    if (!Number.isInteger(limit) || limit < 0) { createError.value = 'Max concurrent connections must be 0 (unlimited) or a positive integer'; saving.value = false; return }
    const body: any = { user_id: createForm.value.user_id, formats: createForm.value.formats, max_concurrent_connections: limit }
    if (createForm.value.expires_at) body.expires_at = new Date(createForm.value.expires_at).toISOString()
    const result = await api.post<any>('/subscriptions', body)
    createOpen.value = false
    secretValue.value = result.token || ''
    secretUrl.value = result.url_path || ''
    secretPaths.value = result.url_paths || {}
    secretTitle.value = 'Subscription token (shown once)'
    secretOpen.value = true
    await load()
  } catch (err) { createError.value = errorMessage(err) } finally { saving.value = false }
}
async function rotate(sub: Subscription) {
  const ok = await ui.confirm({ title: 'Rotate subscription token', message: `Rotate token for ${username(sub.user_id)}?`, resource: sub.token_prefix, impact: 'The old public link stops working immediately; expiry is preserved.', danger: true, confirmLabel: 'Rotate token' })
  if (!ok) return
  try {
    const result = await api.post<any>(`/subscriptions/${sub.id}/rotate`, {}, { headers: { 'If-Match': `"${sub.version}"` } })
    secretValue.value = result.token || ''; secretUrl.value = result.url_path || ''; secretPaths.value = result.url_paths || {}; secretTitle.value = 'Rotated subscription token (shown once)'; secretOpen.value = true
    await load()
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function revoke(sub: Subscription) {
  const ok = await ui.confirm({ title: 'Revoke subscription', message: `Revoke subscription for ${username(sub.user_id)}?`, resource: sub.token_prefix, impact: 'Public delivery fails closed immediately. The record is retained for audit; a new subscription can be created later.', danger: true, confirmLabel: 'Revoke' })
  if (!ok) return
  try { await api.delete(`/subscriptions/${sub.id}`); ui.success('Subscription revoked'); await load() } catch (err) { ui.error('Revoke failed', errorMessage(err)) }
}
function toggleSelected(id: string) { selected.value = selected.value.includes(id) ? selected.value.filter((x) => x !== id) : [...selected.value, id] }
function openBulk() { bulkPreview.value = null; bulkAction.value = 'rotate'; bulkExpires.value = ''; bulkOpen.value = true }
async function previewBulk() {
  bulkBusy.value = true
  try {
    bulkPreview.value = await api.post<any>('/subscriptions/bulk/preview', {
      action: bulkAction.value, subscription_ids: selected.value,
      expires_at: bulkExpires.value ? new Date(bulkExpires.value).toISOString() : undefined,
      clear_expires_at: bulkAction.value === 'clear_expiry',
    })
  } catch (err) { ui.error('Preview failed', errorMessage(err)) } finally { bulkBusy.value = false }
}
async function executeBulk() {
  const ok = await ui.confirm({ title: 'Execute bulk subscription action', message: `Apply “${bulkAction.value}” to ${selected.value.length} subscription(s)?`, resource: `${selected.value.length} subscriptions`, impact: bulkAction.value === 'rotate' ? 'New one-time tokens are displayed in the result; old links are invalidated immediately.' : 'Changes are applied per subscription with per-item results and audit records.', danger: ['revoke', 'rotate'].includes(bulkAction.value), confirmLabel: 'Execute' })
  if (!ok) return
  bulkBusy.value = true
  try {
    bulkPreview.value = await api.post<any>('/subscriptions/bulk/execute', {
      action: bulkAction.value, subscription_ids: selected.value,
      expires_at: bulkExpires.value ? new Date(bulkExpires.value).toISOString() : undefined,
      clear_expires_at: bulkAction.value === 'clear_expiry',
    })
    if (bulkPreview.value.secrets_shown) ui.warning('One-time tokens generated', 'Copy tokens from the result now; they will not be shown again.')
    selected.value = []
    await load()
  } catch (err) { ui.error('Bulk action failed', errorMessage(err)) } finally { bulkBusy.value = false }
}

watch(tab, (value) => { if (value === 'analytics') loadAnalytics() })
watch(() => route.query.new, (value) => { if (value === '1') { openCreate(); router.replace({ query: {} }) } })
onMounted(async () => { await loadUsers(); await load(); if (route.query.new === '1') { openCreate(); router.replace({ query: {} }) } })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Subscriptions</h1><div class="page-subtitle">One active subscription per user. Subscription URLs are stored encrypted and remain available on the subscription detail page. Legacy subscriptions without a stored link can be rotated once to generate persistent Xray/sing-box/Mihomo links (old link is invalidated).</div></div>
      <div class="row">
        <router-link to="/plans" class="btn">Plans & templates</router-link>
        <button v-if="auth.can('subscription:write')" type="button" class="btn btn-primary" @click="openCreate">New subscription</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="tabs">
      <button type="button" class="tab" :class="{ active: tab === 'list' }" @click="tab = 'list'">Subscriptions</button>
      <button type="button" class="tab" :class="{ active: tab === 'analytics' }" @click="tab = 'analytics'">Analytics</button>
    </div>

    <div v-if="tab === 'list'" class="card">
      <div class="table-toolbar">
        <select v-model="filters.status" class="select select-sm" aria-label="Status filter" @change="applyFilters"><option value="">All statuses</option><option value="active">Active</option><option value="revoked">Revoked</option></select>
        <select v-model="filters.user_id" class="select select-sm" aria-label="User filter" @change="applyFilters"><option value="">All users</option><option v-for="u in users" :key="u.id" :value="u.id">{{ u.username }}</option></select>
        <button type="button" class="btn btn-sm" @click="resetFilters">Reset</button>
        <span class="spacer" />
        <AppSavedViews resource="subscriptions" :filters="filters" :columns="columns.map((c) => c.key)" sort="created_at_desc" :page-size="limit" @apply="applySavedView" />
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(cursorStack[cursorStack.length - 1] || '')">Refresh</button>
      </div>
      <div v-if="selected.length > 0" class="table-toolbar"><span class="strong">{{ selected.length }} selected</span><button v-if="auth.can('subscription:write')" type="button" class="btn btn-sm btn-primary" @click="openBulk">Bulk actions</button><button type="button" class="btn btn-sm" @click="selected = []">Clear</button></div>
      <AppTable :columns="columns" :rows="subs" :loading="loading" :selectable="auth.can('subscription:write')" :selected-ids="selected" empty-text="No subscriptions match the filters" @toggle="toggleSelected">
        <template #cell-token_prefix="{ row }"><span class="mono">{{ row.token_prefix }}</span></template>
        <template #cell-username="{ row }"><router-link :to="`/users/${row.user_id}`">{{ username(row.user_id) }}</router-link></template>
        <template #cell-status="{ row }"><AppBadge :status="row.status" /></template>
        <template #cell-formats="{ row }"><span v-for="f in row.formats" :key="f" class="tag">{{ f }}</span></template>
        <template #cell-max_concurrent_connections="{ row }"><span class="small">{{ row.max_concurrent_connections === 0 ? 'Unlimited' : row.max_concurrent_connections }}</span></template>
        <template #cell-expires_at="{ row }"><span class="small">{{ formatDate(row.expires_at) }}</span></template>
        <template #cell-fetch_count="{ row }">{{ row.fetch_count }}</template>
        <template #cell-last_fetched_at="{ row }"><span class="small muted">{{ formatRelative(row.last_fetched_at) }}</span></template>
        <template #cell-actions="{ row }">
          <div class="row gap-1">
            <router-link class="btn btn-sm" :to="`/subscriptions/${row.id}`">Open</router-link>
            <button v-if="auth.can('subscription:write') && row.status === 'active'" type="button" class="btn btn-sm" @click="rotate(row)">Rotate</button>
            <button v-if="auth.can('subscription:write') && row.status === 'active'" type="button" class="btn btn-sm btn-danger" @click="revoke(row)">Revoke</button>
          </div>
        </template>
      </AppTable>
      <AppPagination :has-prev="cursorStack.length > 0" :has-next="!!nextCursor" :info="`${subs.length} subscription(s)`" :loading="loading" @prev="prevPage" @next="nextPage" />
    </div>

    <div v-else class="stack">
      <div class="row-between"><h2>Subscription analytics</h2><select v-model="analyticsRange" class="select select-sm" @change="loadAnalytics"><option value="7d">Last 7 days</option><option value="30d">Last 30 days</option><option value="90d">Last 90 days</option><option value="all">All time</option></select></div>
      <div v-if="analytics" class="grid grid-4">
        <div class="card kpi-card"><div class="kpi-label">Deliveries</div><div class="kpi-value">{{ formatNumber(analytics.total_deliveries, 0) }}</div><div class="kpi-meta">{{ analytics.success }} success · {{ analytics.denied }} denied</div></div>
        <div class="card kpi-card"><div class="kpi-label">Active subscriptions</div><div class="kpi-value">{{ analytics.active }}</div><div class="kpi-meta">{{ analytics.expiring_7d }} expiring ≤7d · {{ analytics.expiring_30d }} ≤30d</div></div>
        <div class="card kpi-card"><div class="kpi-label">Rotations / revocations</div><div class="kpi-value">{{ analytics.rotations }} / {{ analytics.revocations }}</div><div class="kpi-meta">Derived from immutable audit events</div></div>
        <div class="card kpi-card"><div class="kpi-label">Expired active</div><div class="kpi-value">{{ analytics.expired_active }}</div><div class="kpi-meta">Public delivery fails closed for these</div></div>
      </div>
      <div class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Delivery outcomes</h2></div><div class="card-body"><AppLineChart :series="analyticsSeries" :format-value="(v: number) => formatNumber(v, 0)" y-label="deliveries" /></div></div>
        <div class="card"><div class="card-header"><h2>Format usage</h2></div><div class="card-body"><AppBarChart :items="formatItems" :format-value="(v: number) => formatNumber(v, 0)" /></div></div>
      </div>
      <div class="card"><div class="card-body small muted">Only aggregate hourly counters are stored (subscription, format, success/denied). No raw IP addresses, user agents, or tokens are stored in analytics.</div></div>
    </div>

    <AppModal :open="createOpen" title="Create subscription" size="md" @close="createOpen = false">
      <div v-if="createError" class="alert-banner danger mb-3">{{ createError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="s-user">User</label><select id="s-user" v-model="createForm.user_id" class="select"><option value="">Select user…</option><option v-for="u in users" :key="u.id" :value="u.id">{{ u.username }} ({{ u.status }})</option></select></div>
        <div class="form-field"><label>Formats</label><div class="row"><label v-for="f in allFormats" :key="f" class="checkbox-row"><input v-model="createForm.formats" type="checkbox" :value="f" />{{ f }}</label></div><span class="form-help">xray and singbox-full are complete native app-import configurations and automatically provide both Normal and Fragment links; mihomo is complete YAML. uri/clash/singbox/json remain legacy compatibility formats.</span></div>
        <div class="form-field"><label for="s-exp">Independent expiry (optional)</label><input id="s-exp" v-model="createForm.expires_at" type="datetime-local" class="input" /><span class="form-help">Omitted means no independent expiry; user expiry still applies.</span></div>
        <div class="form-field"><label for="s-conn">Max concurrent connections (0 = unlimited)</label><input id="s-conn" v-model.number="createForm.max_concurrent_connections" type="number" min="0" step="1" class="input" /><span class="form-help">Positive values such as 1, 2, 3 or 5 cap simultaneous connections across all linked Interfaces; 0 explicitly means unlimited.</span></div>
      </div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving || createForm.formats.length === 0" @click="createSubscription">{{ saving ? 'Creating…' : 'Create subscription' }}</button></template>
    </AppModal>

    <AppModal :open="secretOpen" :title="secretTitle" size="lg" @close="secretOpen = false">
      <div class="alert-banner success mb-3">These links are stored encrypted and remain available from the subscription detail page for administrators.</div>
      <dl class="kv-list">
        <dt>Token</dt><dd class="mono">{{ secretValue }}</dd>
        <dt>Default path</dt><dd class="mono">{{ secretUrl }}</dd>
      </dl>
      <div v-if="nativeFormats.some((f) => secretPaths[f])" class="stack-sm mt-3">
        <div class="row-between"><strong>Native subscription URLs</strong><button type="button" class="btn btn-sm" @click="copyNativeUrls">Copy all native URLs</button></div>
        <div v-for="f in nativeFormats" :key="f" v-show="secretPaths[f]" class="form-field">
          <label>{{ nativeLabels[f] }} <span class="tag">{{ f }}</span></label>
          <div class="row">
            <input class="input mono" readonly :value="absoluteUrl(secretPaths[f] || '')" />
            <button type="button" class="btn btn-sm" @click="copyText(absoluteUrl(secretPaths[f] || ''), nativeLabels[f])">Copy</button>
          </div>
        </div>
        <span class="form-help">Each URL returns a complete native config containing curated Hysteria 2 variants, selector/auto-selection/fallback, DNS/routing and safe defaults.</span>
      </div>
      <div v-else class="small muted mt-3">No native formats are enabled on this subscription; enable xray, singbox-full and mihomo in the subscription formats to receive native URLs.</div>
      <template #footer><button type="button" class="btn" @click="copySecret">Copy token</button><button type="button" class="btn btn-primary" @click="secretOpen = false; secretValue = ''; secretUrl = ''; secretPaths = {}">Done</button></template>
    </AppModal>

    <AppModal :open="bulkOpen" title="Bulk subscription actions" size="lg" @close="bulkOpen = false">
      <div class="stack">
        <div class="form-grid">
          <div class="form-field"><label for="bs-action">Action</label><select id="bs-action" v-model="bulkAction" class="select"><option value="rotate">Rotate tokens</option><option value="revoke">Revoke</option><option value="set_expiry">Set expiry</option><option value="clear_expiry">Clear expiry</option></select></div>
          <div v-if="bulkAction === 'set_expiry'" class="form-field"><label for="bs-exp">New expiry</label><input id="bs-exp" v-model="bulkExpires" type="datetime-local" class="input" /></div>
        </div>
        <div class="row"><button type="button" class="btn" :disabled="bulkBusy" @click="previewBulk">Preview</button><button type="button" class="btn btn-primary" :disabled="bulkBusy || !bulkPreview" @click="executeBulk">Execute</button></div>
        <div v-if="bulkPreview" class="card table-wrap"><table class="table"><thead><tr><th>ID</th><th>Status</th><th>Result</th><th>One-time token</th></tr></thead><tbody>
          <tr v-for="item in bulkPreview.items" :key="item.id"><td class="mono small">{{ item.id }}</td><td>{{ item.status || '—' }}</td><td><AppBadge v-if="item.ok" status="success" /><span v-else class="small text-danger">{{ item.error }}</span></td><td class="mono small">{{ item.token || '—' }}</td></tr>
        </tbody></table></div>
        <div v-if="bulkPreview?.secrets_shown" class="alert-banner warning">One-time tokens are visible in this result only. Copy them now; they will not be shown again.</div>
      </div>
    </AppModal>
  </div>
</template>