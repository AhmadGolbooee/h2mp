<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { DashboardPreference, DashboardView } from '@/api/types'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppLineChart from '@/components/ui/AppLineChart.vue'
import AppBarChart from '@/components/ui/AppBarChart.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatNumber, formatRate, formatRelative, statusTone, titleCase } from '@/utils/format'

const ui = useUiStore()

interface WidgetDef { id: string; label: string; span: number; description: string }
const widgetCatalog: WidgetDef[] = [
  { id: 'kpi_users', label: 'Users', span: 3, description: 'Total, active, disabled users and quota-exceeded count' },
  { id: 'kpi_subscriptions', label: 'Subscriptions', span: 3, description: 'Active and expiring subscriptions' },
  { id: 'kpi_instances', label: 'Instances', span: 3, description: 'Total, running, failed instances and health' },
  { id: 'kpi_traffic', label: 'Traffic summary', span: 3, description: 'Upload/download totals, current rates and period comparison' },
  { id: 'traffic_chart', label: 'Traffic chart', span: 8, description: 'Historical traffic series for selected range' },
  { id: 'resource_metrics', label: 'System resources', span: 4, description: 'Latest real CPU, memory, disk and network metrics' },
  { id: 'alerts', label: 'Active alerts', span: 6, description: 'Open alerts and severities from alert engine' },
  { id: 'instance_health', label: 'Instance health', span: 6, description: 'Instance status distribution' },
  { id: 'operations', label: 'Recent operations', span: 6, description: 'Latest operation tasks and failed operations' },
  { id: 'audit', label: 'Recent audit events', span: 6, description: 'Latest administrative activity' },
  { id: 'accounting_gaps', label: 'Accounting gaps', span: 4, description: 'Open accounting gaps count' },
  { id: 'quota_usage', label: 'Quota status', span: 4, description: 'Quota-exceeded users count' },
  { id: 'server_health', label: 'Server health', span: 4, description: 'Local server/agent status' },
]
const defaultOrder = widgetCatalog.map((w) => w.id)
const defaultVisible = ['kpi_users', 'kpi_subscriptions', 'kpi_instances', 'kpi_traffic', 'traffic_chart', 'resource_metrics', 'alerts', 'instance_health', 'operations', 'audit']

const range = ref('7d')
const customFrom = ref('')
const customTo = ref('')
const data = ref<DashboardView | null>(null)
const pref = ref<DashboardPreference | null>(null)
const loading = ref(true)
const refreshing = ref(false)
const error = ref('')
const lastUpdated = ref('')
const stale = ref(false)
const failureCount = ref(0)
const widgetOrder = ref<string[]>([...defaultOrder])
const visibleWidgets = ref<string[]>([...defaultVisible])
const configOpen = ref(false)
const draftOrder = ref<string[]>([])
const draftVisible = ref<string[]>([])
const refreshSeconds = ref(30)
let controller: AbortController | null = null
let timer: ReturnType<typeof setTimeout> | null = null
let stopped = false

const rangeLabel = computed(() => {
  const map: Record<string, string> = { today: 'Today', yesterday: 'Yesterday', '7d': 'Last 7 days', '30d': 'Last 30 days', current_month: 'Current month', previous_month: 'Previous month', custom: 'Custom range' }
  return map[range.value] || range.value
})
const orderedWidgets = computed(() => {
  const byId = new Map(widgetCatalog.map((w) => [w.id, w]))
  return widgetOrder.value.filter((id) => visibleWidgets.value.includes(id) && byId.has(id)).map((id) => byId.get(id)!)
})
const metrics = computed(() => data.value?.resource_metrics || {})
const resourceRows = computed(() => [
  { key: 'cpu_percent', label: 'CPU', value: metrics.value.cpu_percent, max: 100, unit: '%' },
  { key: 'memory_percent', label: 'Memory', value: metrics.value.memory_percent, max: 100, unit: '%' },
  { key: 'disk_percent', label: 'Disk', value: metrics.value.disk_percent, max: 100, unit: '%' },
  { key: 'load1', label: 'Load (1m)', value: metrics.value.load1, max: 8, unit: '' },
])
const resourceUnsupported = computed(() => {
  const m = metrics.value
  return [
    m.cpu_percent === undefined ? 'CPU' : '',
    m.memory_percent === undefined ? 'Memory' : '',
    m.disk_percent === undefined ? 'Disk' : '',
    m.load1 === undefined ? 'Load' : '',
  ].filter(Boolean)
})
const chartSeries = computed(() => {
  const series = data.value?.traffic_series || []
  return [
    { name: 'Download', tone: 'primary' as const, points: series.map((p) => ({ label: formatDateTime(p.bucket_start).slice(5, 16), value: p.rx_bytes })) },
    { name: 'Upload', tone: 'secondary' as const, points: series.map((p) => ({ label: formatDateTime(p.bucket_start).slice(5, 16), value: p.tx_bytes })) },
  ]
})
const instanceHealthItems = computed(() => Object.entries(data.value?.instance_health || {}).map(([label, value]) => ({ label: titleCase(label), value, tone: statusTone(label) === 'danger' ? 'danger' as const : statusTone(label) === 'warning' ? 'warning' as const : 'primary' as const })))
const alertItems = computed(() => data.value?.alerts || [])

function prefFromApi(p: DashboardPreference) {
  pref.value = p
  refreshSeconds.value = Math.max(5, Math.min(600, p.refresh_seconds || 30))
  const cfg = p.dashboard || {}
  const order = Array.isArray(cfg.order) && cfg.order.length ? cfg.order.filter((id: string) => defaultOrder.includes(id)) : [...defaultOrder]
  for (const id of defaultOrder) if (!order.includes(id)) order.push(id)
  widgetOrder.value = order
  const savedWidgets = Array.isArray(cfg.widgets) ? cfg.widgets.filter((id: string) => defaultOrder.includes(id)) : null
  const hidden = Array.isArray(cfg.hidden) ? cfg.hidden : []
  visibleWidgets.value = savedWidgets ? savedWidgets.filter((id: string) => !hidden.includes(id)) : defaultVisible.filter((id) => !hidden.includes(id))
}

async function loadPreference() {
  try {
    const p = await api.get<DashboardPreference>('/preferences/dashboard')
    prefFromApi(p)
  } catch {
    // defaults remain
  }
}

async function load(silent = false) {
  if (controller) controller.abort()
  controller = new AbortController()
  if (!silent) loading.value = true
  else refreshing.value = true
  try {
    const query: Record<string, string> = { range: range.value }
    if (range.value === 'custom') {
      if (!customFrom.value || !customTo.value) { loading.value = false; refreshing.value = false; return }
      query.from = new Date(customFrom.value).toISOString()
      query.to = new Date(customTo.value).toISOString()
    }
    data.value = await api.get<DashboardView>('/dashboard', { query, signal: controller.signal })
    error.value = ''
    failureCount.value = 0
    stale.value = false
    lastUpdated.value = new Date().toISOString()
  } catch (err) {
    if ((err as Error).name === 'AbortError') return
    failureCount.value++
    error.value = errorMessage(err)
    stale.value = true
  } finally {
    loading.value = false
    refreshing.value = false
    controller = null
    schedule()
  }
}

function schedule() {
  if (timer) clearTimeout(timer)
  timer = null
  if (stopped) return
  const backoff = failureCount.value > 0 ? Math.min(refreshSeconds.value * Math.pow(2, Math.min(failureCount.value, 4)), 300) : refreshSeconds.value
  timer = setTimeout(() => load(true), backoff * 1000)
}

function setRange(value: string) {
  range.value = value
  if (value !== 'custom') load()
}
function applyCustom() { if (customFrom.value && customTo.value) load() }

function openConfig() {
  draftOrder.value = [...widgetOrder.value]
  draftVisible.value = [...visibleWidgets.value]
  configOpen.value = true
}
function moveWidget(index: number, delta: number) {
  const next = index + delta
  if (next < 0 || next >= draftOrder.value.length) return
  const copy = [...draftOrder.value]
  const [item] = copy.splice(index, 1)
  copy.splice(next, 0, item)
  draftOrder.value = copy
}

async function saveConfig() {
  const cfg = {
    widgets: draftVisible.value,
    hidden: defaultOrder.filter((id) => !draftVisible.value.includes(id)),
    order: draftOrder.value,
    layout: 'grid',
  }
  try {
    const updated = await api.put<DashboardPreference>('/preferences/dashboard', { dashboard: cfg, refresh_seconds: refreshSeconds.value })
    prefFromApi(updated)
    configOpen.value = false
    ui.success('Dashboard layout saved')
  } catch (err) {
    ui.error('Unable to save dashboard layout', errorMessage(err))
  }
}

function saveRefreshPreference() {
  if (!pref.value) return
  const cfg = pref.value.dashboard || {}
  api.put<DashboardPreference>('/preferences/dashboard', { dashboard: cfg, refresh_seconds: refreshSeconds.value })
    .then((updated) => { prefFromApi(updated); ui.success('Refresh interval updated'); schedule() })
    .catch((err) => ui.error('Unable to save refresh interval', errorMessage(err)))
}

watch([range, customFrom, customTo], () => { if (range.value === 'custom' && customFrom.value && customTo.value) load() })

onMounted(async () => {
  await loadPreference()
  await load()
})
onBeforeUnmount(() => {
  stopped = true
  if (timer) clearTimeout(timer)
  if (controller) controller.abort()
})
</script>

<template>
  <div>
    <div class="page-header">
      <div>
        <h1>Dashboard</h1>
        <div class="page-subtitle">Real-time operational overview from live backend data · {{ rangeLabel }}</div>
      </div>
      <div class="row">
        <select class="select select-sm" aria-label="Time range" :value="range" @change="setRange(($event.target as HTMLSelectElement).value)">
          <option value="today">Today</option>
          <option value="yesterday">Yesterday</option>
          <option value="7d">Last 7 days</option>
          <option value="30d">Last 30 days</option>
          <option value="current_month">Current month</option>
          <option value="previous_month">Previous month</option>
          <option value="custom">Custom range</option>
        </select>
        <template v-if="range === 'custom'">
          <input v-model="customFrom" type="datetime-local" class="input input-sm" aria-label="From time" />
          <input v-model="customTo" type="datetime-local" class="input input-sm" aria-label="To time" />
          <button type="button" class="btn btn-sm btn-primary" @click="applyCustom">Apply</button>
        </template>
        <select class="select select-sm" aria-label="Refresh interval" :value="refreshSeconds" @change="refreshSeconds = Number(($event.target as HTMLSelectElement).value); saveRefreshPreference()">
          <option :value="10">Refresh 10s</option>
          <option :value="30">Refresh 30s</option>
          <option :value="60">Refresh 1m</option>
          <option :value="300">Refresh 5m</option>
        </select>
        <button type="button" class="btn btn-sm" :disabled="loading || refreshing" @click="load(true)"><AppIcon name="refresh" :size="15" /> {{ refreshing ? 'Refreshing…' : 'Refresh' }}</button>
        <button type="button" class="btn btn-sm" @click="openConfig"><AppIcon name="settings" :size="15" /> Customize</button>
      </div>
    </div>

    <div class="alert-banner mb-4 row-between">
      <span>New installation? Use the <strong>Setup wizard</strong> to create and verify your first instance, access profile, client user and subscription through the panel.</span>
      <router-link to="/onboarding" class="btn btn-sm btn-primary">Open setup wizard</router-link>
    </div>

    <div v-if="error" class="alert-banner danger mb-4">
      {{ error }}
      <span v-if="stale" class="small"> · showing last known data from {{ formatRelative(lastUpdated) }}</span>
    </div>
    <div v-if="stale && data" class="alert-banner warning mb-4">Data may be stale. Last successful update: {{ formatDateTime(lastUpdated) }}.</div>

    <div class="row-between mb-3">
      <span class="small muted">Last updated: <strong>{{ lastUpdated ? formatDateTime(lastUpdated) : '—' }}</strong> · Range {{ formatDateTime(data?.from) }} — {{ formatDateTime(data?.to) }}</span>
      <span v-if="data?.metrics_stale" class="badge badge-warning"><span class="status-dot" />Monitoring data stale</span>
    </div>

    <AppSkeleton v-if="loading && !data" :rows="6" />
    <template v-else-if="data">
      <div class="widget-grid">
        <template v-for="widget in orderedWidgets" :key="widget.id">
          <section v-if="widget.id === 'kpi_users'" class="card kpi-card widget-span-3">
            <div class="kpi-label">Users <AppIcon name="users" :size="15" /></div>
            <div class="kpi-value">{{ formatNumber(data.summary.total_users, 0) }}</div>
            <div class="kpi-meta">Active {{ data.summary.active_users }} · Disabled {{ data.summary.disabled_users }} · Quota exceeded {{ data.summary.quota_exceeded_users }}</div>
          </section>
          <section v-else-if="widget.id === 'kpi_subscriptions'" class="card kpi-card widget-span-3">
            <div class="kpi-label">Subscriptions <AppIcon name="subscription" :size="15" /></div>
            <div class="kpi-value">{{ formatNumber(data.summary.active_subscriptions, 0) }}</div>
            <div class="kpi-meta">Expiring within 7 days: {{ data.summary.expiring_subscriptions }}</div>
          </section>
          <section v-else-if="widget.id === 'kpi_instances'" class="card kpi-card widget-span-3">
            <div class="kpi-label">Instances <AppIcon name="instances" :size="15" /></div>
            <div class="kpi-value">{{ formatNumber(data.summary.total_instances, 0) }}</div>
            <div class="kpi-meta">Running {{ data.summary.running_instances }} · Failed/Degraded {{ data.summary.failed_instances }}</div>
          </section>
          <section v-else-if="widget.id === 'kpi_traffic'" class="card kpi-card widget-span-3">
            <div class="kpi-label">Traffic ({{ rangeLabel }}) <AppIcon name="analytics" :size="15" /></div>
            <div class="kpi-value">{{ formatBytes(data.summary.total_bytes) }}</div>
            <div class="kpi-meta">↑ {{ formatRate(data.summary.upload_bytes_per_second) }} · ↓ {{ formatRate(data.summary.download_bytes_per_second) }}</div>
            <div class="kpi-meta">
              vs previous:
              <span :class="data.comparison.delta_percent >= 0 ? 'kpi-delta-up' : 'kpi-delta-down'">{{ data.comparison.delta_percent >= 0 ? '+' : '' }}{{ formatNumber(data.comparison.delta_percent) }}%</span>
            </div>
          </section>
          <section v-else-if="widget.id === 'traffic_chart'" class="card widget-span-8">
            <div class="card-header"><h3>Traffic series</h3><span class="small muted">{{ formatBytes(data.summary.total_bytes) }} total</span></div>
            <div class="card-body"><AppLineChart :series="chartSeries" :format-value="formatBytes" y-label="Traffic bytes" /></div>
          </section>
          <section v-else-if="widget.id === 'resource_metrics'" class="card widget-span-4">
            <div class="card-header"><h3>System resources</h3><AppBadge v-if="data.metrics_stale" status="stale" tone="warning" /><AppBadge v-else status="ok" /></div>
            <div class="card-body stack-sm">
              <template v-if="Object.keys(metrics).length">
                <div v-for="row in resourceRows" :key="row.key" class="stack-sm">
                  <div class="row-between small"><span>{{ row.label }}</span><strong>{{ row.value !== undefined ? formatNumber(row.value) + row.unit : 'Unsupported' }}</strong></div>
                  <progress v-if="row.value !== undefined" class="progress" :class="{ warning: (row.value / row.max) > 0.75, danger: (row.value / row.max) > 0.9 }" :value="row.value" :max="row.max" />
                </div>
                <div class="small muted">Network RX {{ formatBytes(metrics.network_rx_bytes) }} · TX {{ formatBytes(metrics.network_tx_bytes) }}</div>
                <div class="small muted">Uptime {{ metrics.uptime_seconds ? formatNumber(metrics.uptime_seconds / 3600) + 'h' : 'unsupported' }} · Last sample {{ formatRelative(data.last_collected_at) }}</div>
              </template>
              <div v-else class="empty-state">No metrics collected yet.</div>
              <div v-if="resourceUnsupported.length" class="small muted">Unsupported on this host: {{ resourceUnsupported.join(', ') }}</div>
              <router-link to="/monitoring" class="small">Open monitoring →</router-link>
            </div>
          </section>
          <section v-else-if="widget.id === 'alerts'" class="card widget-span-6">
            <div class="card-header"><h3>Active alerts</h3><span class="small muted">{{ data.summary.active_alerts }} active · {{ data.summary.critical_alerts }} critical</span></div>
            <div class="card-body tight">
              <div v-if="alertItems.length === 0" class="empty-state">No active alerts</div>
              <div v-for="alert in alertItems.slice(0, 5)" :key="alert.id" class="notification-item">
                <div class="spacer">
                  <div class="row gap-1"><AppBadge :status="alert.severity" :tone="alert.severity === 'critical' ? 'danger' : alert.severity === 'warning' ? 'warning' : 'info'" /><span class="small muted">{{ formatRelative(alert.starts_at) }}</span></div>
                  <div class="strong small">{{ alert.summary }}</div>
                </div>
              </div>
            </div>
            <div class="card-body tight"><router-link to="/alerts" class="small">Open alert center →</router-link></div>
          </section>
          <section v-else-if="widget.id === 'instance_health'" class="card widget-span-6">
            <div class="card-header"><h3>Instance health</h3><span class="small muted">{{ data.summary.running_instances }}/{{ data.summary.total_instances }} running</span></div>
            <div class="card-body">
              <AppBarChart v-if="instanceHealthItems.length" :items="instanceHealthItems" :height="200" :format-value="(v: number) => String(v)" />
              <div v-else class="empty-state">No instances yet</div>
            </div>
          </section>
          <section v-else-if="widget.id === 'operations'" class="card widget-span-6">
            <div class="card-header"><h3>Recent operations</h3><span class="small muted">{{ data.summary.failed_operations }} failed in range</span></div>
            <div class="table-wrap">
              <table class="table">
                <thead><tr><th>Type</th><th>Target</th><th>Status</th><th>Created</th></tr></thead>
                <tbody>
                  <tr v-for="task in data.recent_operations.slice(0, 6)" :key="task.id">
                    <td>{{ task.type }}</td><td class="mono small">{{ task.target_id.slice(0, 8) }}</td><td><AppBadge :status="task.status" /></td><td class="small muted">{{ formatRelative(task.created_at) }}</td>
                  </tr>
                  <tr v-if="data.recent_operations.length === 0"><td colspan="4" class="table-empty">No operations yet</td></tr>
                </tbody>
              </table>
            </div>
            <div class="card-body tight"><router-link to="/operations" class="small">Open operation history →</router-link></div>
          </section>
          <section v-else-if="widget.id === 'audit'" class="card widget-span-6">
            <div class="card-header"><h3>Recent audit events</h3></div>
            <div class="table-wrap">
              <table class="table">
                <thead><tr><th>Action</th><th>Resource</th><th>Outcome</th><th>Time</th></tr></thead>
                <tbody>
                  <tr v-for="ev in data.recent_audit.slice(0, 6)" :key="ev.id">
                    <td>{{ ev.action }}</td><td class="small">{{ ev.resource_type }}</td><td><AppBadge :status="ev.outcome" :tone="ev.outcome === 'success' ? 'success' : 'danger'" /></td><td class="small muted">{{ formatRelative(ev.ts) }}</td>
                  </tr>
                  <tr v-if="data.recent_audit.length === 0"><td colspan="4" class="table-empty">No audit events yet</td></tr>
                </tbody>
              </table>
            </div>
          </section>
          <section v-else-if="widget.id === 'accounting_gaps'" class="card kpi-card widget-span-4">
            <div class="kpi-label">Accounting gaps <AppIcon name="accounting" :size="15" /></div>
            <div class="kpi-value">{{ data.summary.open_gaps }}</div>
            <div class="kpi-meta">Open gaps fail closed for new sessions. <router-link to="/reconciliation">Reconciliation →</router-link></div>
          </section>
          <section v-else-if="widget.id === 'quota_usage'" class="card kpi-card widget-span-4">
            <div class="kpi-label">Quota status <AppIcon name="plans" :size="15" /></div>
            <div class="kpi-value">{{ data.summary.quota_exceeded_users }}</div>
            <div class="kpi-meta">Users currently marked quota exceeded (M7 policy semantics preserved).</div>
          </section>
          <section v-else-if="widget.id === 'server_health'" class="card kpi-card widget-span-4">
            <div class="kpi-label">Server health <AppIcon name="monitor" :size="15" /></div>
            <div class="kpi-value"><AppBadge :status="data.server_status || 'unknown'" /></div>
            <div class="kpi-meta">Local server/agent status. <router-link to="/settings">System info →</router-link></div>
          </section>
        </template>
      </div>
      <div v-if="orderedWidgets.length === 0" class="card mt-4"><div class="empty-state"><div class="empty-title">No widgets visible</div><button type="button" class="btn btn-primary mt-3" @click="openConfig">Customize dashboard</button></div></div>
    </template>

    <AppModal :open="configOpen" title="Customize dashboard" size="lg" @close="configOpen = false">
      <div class="stack">
        <div class="form-field">
          <label for="dash-refresh">Automatic refresh interval (seconds, 5–600)</label>
          <input id="dash-refresh" v-model.number="refreshSeconds" type="number" min="5" max="600" class="input" />
        </div>
        <p class="small muted">Toggle widgets and reorder them. Preferences are saved per administrator and persist server-side.</p>
        <div class="widget-config-list">
          <div v-for="(id, idx) in draftOrder" :key="id" class="widget-config-item">
            <label class="checkbox-row">
              <input v-model="draftVisible" type="checkbox" :value="id" />
              <span>
                <span class="strong">{{ widgetCatalog.find((w) => w.id === id)?.label || id }}</span>
                <span class="small muted"> — {{ widgetCatalog.find((w) => w.id === id)?.description }}</span>
              </span>
            </label>
            <div class="row gap-1">
              <button type="button" class="btn btn-sm" :disabled="idx === 0" aria-label="Move up" @click="moveWidget(idx, -1)">↑</button>
              <button type="button" class="btn btn-sm" :disabled="idx === draftOrder.length - 1" aria-label="Move down" @click="moveWidget(idx, 1)">↓</button>
            </div>
          </div>
        </div>
      </div>
      <template #footer>
        <button type="button" class="btn" @click="configOpen = false">Cancel</button>
        <button type="button" class="btn btn-primary" @click="saveConfig">Save layout</button>
      </template>
    </AppModal>
  </div>
</template>
