<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { GlobalLive, MetricSeries, MetricsQueryView, MonitoringSnapshot, ServerHealth, ServerInfo } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppLineChart from '@/components/ui/AppLineChart.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatNumber, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const snapshot = ref<MonitoringSnapshot | null>(null)
const metricNames = ref<string[]>([])
const selectedMetrics = ref<string[]>(['cpu_percent'])
const history = ref<MetricsQueryView | null>(null)
const servers = ref<ServerInfo[]>([])
const serverHealth = ref<ServerHealth | null>(null)
const loading = ref(true)
const historyLoading = ref(false)
const collecting = ref(false)
const error = ref('')
const rangeHours = ref(1)
const stepSeconds = ref(60)
const live = ref<GlobalLive | null>(null)
const liveLoading = ref(false)
const liveError = ref('')
let liveTimer: ReturnType<typeof setInterval> | null = null

const metricOptions = computed(() => Array.from(new Set([...metricNames.value, ...selectedMetrics.value])).sort())
const percentMetrics = computed(() => [
  { key: 'cpu_percent', label: 'CPU usage', max: 100, unit: '%' },
  { key: 'memory_percent', label: 'Memory usage', max: 100, unit: '%' },
  { key: 'disk_percent', label: 'Disk usage', max: 100, unit: '%' },
  { key: 'load1', label: 'Load average (1m)', max: 8, unit: '' },
])
const historySeries = computed(() => {
  const series: MetricSeries[] = history.value?.series || []
  return series.map((s, idx) => ({ name: s.metric_name, tone: idx === 0 ? 'primary' as const : 'secondary' as const, points: s.points.map((p) => ({ label: formatDateTime(p.ts).slice(11, 16), value: p.value })) }))
})
function metricValue(key: string): number | undefined { return snapshot.value?.metrics?.[key] }
function metricSupported(key: string) { return snapshot.value?.metrics?.[key] !== undefined }
function formatMetric(key: string, value: number): string {
  if (key.endsWith('_bytes')) return formatBytes(value)
  if (key.endsWith('_percent')) return `${formatNumber(value)}%`
  return formatNumber(value)
}
function toggleMetric(name: string) {
  selectedMetrics.value = selectedMetrics.value.includes(name) ? selectedMetrics.value.filter((m) => m !== name) : [...selectedMetrics.value, name].slice(0, 6)
}
async function load() {
  loading.value = true; error.value = ''
  try {
    snapshot.value = await api.get<MonitoringSnapshot>('/monitoring/snapshot')
    metricNames.value = (await api.get<{ items: string[] }>('/metrics/names')).items || []
    if (auth.can('server:read')) {
      servers.value = (await api.get<{ items: ServerInfo[] }>('/servers')).items || []
      if (servers.value.length > 0) serverHealth.value = await api.get<ServerHealth>(`/servers/${servers.value[0].server_id}/health`)
    }
    await loadHistory()
    await loadLive()
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadLive() {
  liveLoading.value = true; liveError.value = ''
  try {
    live.value = await api.get<GlobalLive>('/monitoring/live')
  } catch (err) { liveError.value = errorMessage(err) } finally { liveLoading.value = false }
}
function formatRate(value: number): string { return `${formatBytes(value)}/s` }
async function loadHistory() {
  if (selectedMetrics.value.length === 0) { history.value = null; return }
  historyLoading.value = true
  try {
    const to = new Date()
    const from = new Date(to.getTime() - rangeHours.value * 3600000)
    history.value = await api.get<MetricsQueryView>('/metrics/query', { query: { metrics: selectedMetrics.value.join(','), from: from.toISOString(), to: to.toISOString(), step: stepSeconds.value, limit: 4000 } })
  } catch (err) { ui.error('Unable to load metric history', errorMessage(err)) } finally { historyLoading.value = false }
}
async function collectNow() {
  collecting.value = true
  try {
    snapshot.value = await api.post<MonitoringSnapshot>('/monitoring/collect')
    ui.success('Metrics collected')
    await loadHistory()
  } catch (err) { ui.error('Collection failed', errorMessage(err)) } finally { collecting.value = false }
}
onMounted(() => {
  load()
  liveTimer = setInterval(loadLive, 5000)
})
onUnmounted(() => { if (liveTimer) clearInterval(liveTimer) })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Server monitoring</h1><div class="page-subtitle">Bounded non-root local collector. Unsupported metrics are reported explicitly, never fabricated. Remote Agent metrics remain M12.</div></div>
      <div class="row">
        <button type="button" class="btn" :disabled="loading" @click="load">Refresh</button>
        <button v-if="auth.can('monitoring:read')" type="button" class="btn btn-primary" :disabled="collecting" @click="collectNow">{{ collecting ? 'Collecting…' : 'Collect now' }}</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !snapshot" :rows="6" />
    <template v-else>
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Collection status</div><div class="kpi-value"><AppBadge :tone="snapshot?.stale ? 'warning' : 'success'" :label="snapshot?.stale ? 'Stale' : 'Fresh'" /></div><div class="kpi-meta">Last sample {{ formatRelative(snapshot?.ts) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Local server/agent</div><div class="kpi-value small-title"><AppBadge :status="serverHealth?.status || serverHealth?.agent?.status || 'unknown'" /></div><div class="kpi-meta">{{ serverHealth ? `${serverHealth.instance_count} instance(s) · ${serverHealth.running_count} running` : 'Server identity not initialized' }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Collector duration</div><div class="kpi-value">{{ formatNumber(snapshot?.duration_ms ?? 0, 1) }} ms</div><div class="kpi-meta">{{ Object.keys(snapshot?.metrics || {}).length }} metric(s) available</div></div>
        <div class="card kpi-card"><div class="kpi-label">Unsupported metrics</div><div class="kpi-value">{{ snapshot?.unsupported?.length || 0 }}</div><div class="kpi-meta">{{ snapshot?.unsupported?.length ? 'Host metrics unavailable on this platform' : 'All expected host metrics available' }}</div></div>
      </div>

      <div class="card mb-4">
        <div class="card-header">
          <h2>Live users, sessions &amp; traffic</h2>
          <div class="row">
            <span class="small muted">Authoritative Core /online + accepted usage deltas · auto-refresh 5s</span>
            <AppBadge :tone="live?.online_data_stale ? 'warning' : 'success'" :label="live?.online_data_stale ? `${live?.stale_interfaces || 0} stale Interface(s)` : 'Fresh'" />
            <button type="button" class="btn btn-sm" :disabled="liveLoading" @click="loadLive">Refresh live</button>
          </div>
        </div>
        <div class="card-body">
          <div v-if="liveError" class="alert-banner danger mb-3">{{ liveError }}</div>
          <div class="grid grid-4 mb-3">
            <div class="kpi-card"><div class="kpi-label">Connected users (deduplicated)</div><div class="kpi-value">{{ live?.connected_users ?? 0 }}</div><div class="kpi-meta">Unique users across all Interfaces</div></div>
            <div class="kpi-card"><div class="kpi-label">Active sessions</div><div class="kpi-value">{{ formatNumber(live?.active_sessions ?? 0, 0) }}</div><div class="kpi-meta">Fresh Core /online connection counts</div></div>
            <div class="kpi-card"><div class="kpi-label">Upload rate</div><div class="kpi-value small-title">{{ formatRate(live?.total_upload_bytes_per_second ?? 0) }}</div><div class="kpi-meta">Last {{ live?.window_seconds || 60 }}s accepted deltas</div></div>
            <div class="kpi-card"><div class="kpi-label">Download rate</div><div class="kpi-value small-title">{{ formatRate(live?.total_download_bytes_per_second ?? 0) }}</div><div class="kpi-meta">Window {{ formatBytes(live?.tx_bytes_window ?? 0) }} up / {{ formatBytes(live?.rx_bytes_window ?? 0) }} down</div></div>
          </div>
          <div class="table-wrap mb-3">
            <table class="table">
              <thead><tr><th>Interface</th><th>Status</th><th>Connected users</th><th>Active sessions</th><th>Upload</th><th>Download</th><th>Online evidence</th><th>Traffic history</th></tr></thead>
              <tbody>
                <tr v-for="iface in live?.interfaces || []" :key="iface.instance_id">
                  <td><strong>{{ iface.instance_name }}</strong><div class="small muted">{{ iface.server_name || iface.server_id }}</div></td>
                  <td><AppBadge :status="iface.status" /></td>
                  <td>{{ iface.connected_users }}</td>
                  <td>{{ iface.active_sessions }}</td>
                  <td>{{ formatRate(iface.total_upload_bytes_per_second) }}</td>
                  <td>{{ formatRate(iface.total_download_bytes_per_second) }}</td>
                  <td><AppBadge :tone="iface.online_data_stale ? 'warning' : 'success'" :label="iface.online_data_stale ? 'stale' : 'fresh'" /><div class="small muted">{{ formatRelative(iface.online_observed_at) }}</div></td>
                  <td class="small">{{ iface.history.length }} hourly bucket(s) · 24h</td>
                </tr>
                <tr v-if="!(live?.interfaces || []).length"><td colspan="8" class="table-empty">No enabled Interfaces</td></tr>
              </tbody>
            </table>
          </div>
          <div class="table-wrap mb-3">
            <table class="table">
              <thead><tr><th>User</th><th>Sessions</th><th>Interfaces</th><th>Upload</th><th>Download</th><th>Window up / down</th></tr></thead>
              <tbody>
                <tr v-for="user in live?.users || []" :key="user.user_id">
                  <td>{{ user.username }} <span class="small muted">({{ user.user_id.slice(0, 8) }})</span></td>
                  <td>{{ user.sessions }}</td>
                  <td class="small"><span v-for="i in user.instances" :key="i.instance_id" class="tag">{{ i.instance_name }} · {{ i.sessions }} session(s)</span></td>
                  <td>{{ formatRate(user.upload_bytes_per_second) }}</td>
                  <td>{{ formatRate(user.download_bytes_per_second) }}</td>
                  <td class="small">{{ formatBytes(user.tx_bytes_window) }} / {{ formatBytes(user.rx_bytes_window) }}</td>
                </tr>
                <tr v-if="!(live?.users || []).length"><td colspan="6" class="table-empty">No connected users or recent accepted traffic</td></tr>
              </tbody>
            </table>
          </div>
          <details v-for="iface in live?.interfaces || []" :key="`detail-${iface.instance_id}`" class="mb-2">
            <summary class="small strong">{{ iface.instance_name }} · per-user sessions and rates ({{ iface.users.length }})</summary>
            <div class="table-wrap mt-2"><table class="table">
              <thead><tr><th>User</th><th>Sessions</th><th>Upload</th><th>Download</th><th>Window up / down</th></tr></thead>
              <tbody>
                <tr v-for="u in iface.users" :key="u.user_id"><td>{{ u.username }}</td><td>{{ u.sessions }}</td><td>{{ formatRate(u.upload_bytes_per_second) }}</td><td>{{ formatRate(u.download_bytes_per_second) }}</td><td class="small">{{ formatBytes(u.tx_bytes_window) }} / {{ formatBytes(u.rx_bytes_window) }}</td></tr>
                <tr v-if="iface.users.length === 0"><td colspan="5" class="table-empty">No live users</td></tr>
              </tbody>
            </table></div>
          </details>
        </div>
      </div>

      <div class="grid grid-2 mb-4">
        <div class="card"><div class="card-header"><h2>Resource utilization</h2><span class="small muted">Latest sample {{ formatDateTime(snapshot?.ts) }}</span></div><div class="card-body stack-sm">
          <div v-for="m in percentMetrics" :key="m.key" class="stack-sm">
            <div class="row-between small"><span>{{ m.label }}</span><strong>{{ metricSupported(m.key) ? formatMetric(m.key, metricValue(m.key)!) : 'Unsupported' }}</strong></div>
            <progress v-if="metricSupported(m.key)" class="progress" :class="{ warning: (metricValue(m.key)! / m.max) > 0.75, danger: (metricValue(m.key)! / m.max) > 0.9 }" :value="metricValue(m.key)" :max="m.max" />
          </div>
          <div class="grid grid-2 mt-2">
            <div><div class="small muted">Memory used / total</div><div class="strong">{{ formatBytes(metricValue('memory_used_bytes')) }} / {{ formatBytes(metricValue('memory_total_bytes')) }}</div></div>
            <div><div class="small muted">Disk used / total</div><div class="strong">{{ formatBytes(metricValue('disk_used_bytes')) }} / {{ formatBytes(metricValue('disk_total_bytes')) }}</div></div>
            <div><div class="small muted">Network RX / TX</div><div class="strong">{{ formatBytes(metricValue('network_rx_bytes')) }} / {{ formatBytes(metricValue('network_tx_bytes')) }}</div></div>
            <div><div class="small muted">Network RX / TX packets</div><div class="strong">{{ formatNumber(metricValue('network_rx_packets'), 0) }} / {{ formatNumber(metricValue('network_tx_packets'), 0) }}</div></div>
            <div><div class="small muted">Uptime</div><div class="strong">{{ metricValue('uptime_seconds') !== undefined ? formatNumber(metricValue('uptime_seconds')! / 3600) + ' h' : 'Unsupported' }}</div></div>
            <div><div class="small muted">Instance totals</div><div class="strong">{{ metricValue('instance_running') ?? '—' }} running · {{ metricValue('instance_failed') ?? '—' }} failed</div></div>
          </div>
        </div></div>
        <div class="card"><div class="card-header"><h2>Diagnostics summary</h2></div><div class="card-body">
          <dl class="kv-list">
            <dt>Collector up</dt><dd>{{ metricValue('collector_up') === 1 ? 'Yes' : 'No' }}</dd>
            <dt>Last sample</dt><dd>{{ formatDateTime(snapshot?.ts) }}</dd>
            <dt>Stale data</dt><dd>{{ snapshot?.stale ? 'Yes (older than 5 minutes or no data)' : 'No' }}</dd>
            <dt>Open accounting gaps</dt><dd>{{ metricValue('accounting_open_gaps') ?? '—' }}</dd>
            <dt>Server agent status</dt><dd>{{ metricValue('server_agent_status') === 1 ? 'Online' : metricValue('server_agent_status') === 0 ? 'Offline/unavailable' : 'Unsupported' }}</dd>
            <dt>Unsupported</dt><dd><span v-for="u in snapshot?.unsupported || []" :key="u" class="tag">{{ u }}</span><span v-if="!(snapshot?.unsupported || []).length">None</span></dd>
          </dl>
          <div class="alert-banner mt-3">Systemd unit-level health is represented via server/agent status and instance health counts in M9; direct unit inspection is not performed by the unprivileged control plane.</div>
        </div></div>
      </div>

      <div class="card">
        <div class="card-header"><h2>Historical metrics</h2><div class="row">
          <select v-model.number="rangeHours" class="select select-sm" @change="loadHistory"><option :value="1">Last 1 hour</option><option :value="6">Last 6 hours</option><option :value="24">Last 24 hours</option><option :value="168">Last 7 days</option></select>
          <select v-model.number="stepSeconds" class="select select-sm" @change="loadHistory"><option :value="15">15s step</option><option :value="60">1m step</option><option :value="300">5m step</option><option :value="3600">1h step</option></select>
        </div></div>
        <div class="card-body">
          <div class="row mb-3"><span class="small muted">Metrics:</span><label v-for="name in metricOptions" :key="name" class="checkbox-row small"><input type="checkbox" :checked="selectedMetrics.includes(name)" @change="toggleMetric(name)" />{{ name }}</label></div>
          <div v-if="selectedMetrics.length === 0" class="empty-state">Select at least one metric</div>
          <div v-else-if="historyLoading" class="small muted">Loading metric history…</div>
          <AppLineChart v-else-if="historySeries.length && historySeries.some((s) => s.points.length)" :series="historySeries" :format-value="(v: number) => formatNumber(v)" y-label="metric value" />
          <div v-else class="empty-state">No historical samples in the selected range. Collect metrics or wait for the bounded 15s background sampler.</div>
          <div v-if="history" class="small muted mt-2">Range {{ formatDateTime(history.from) }} — {{ formatDateTime(history.to) }} · step {{ history.step_seconds }}s · stale: {{ history.stale ? 'yes' : 'no' }} · last collected {{ formatDateTime(history.last_collected_at) }}</div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.small-title { font-size: 16px; line-height: 1.3; }
</style>