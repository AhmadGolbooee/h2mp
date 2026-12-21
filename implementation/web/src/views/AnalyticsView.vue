<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ClientUser, InstanceList, TrafficAnalyticsView } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppLineChart from '@/components/ui/AppLineChart.vue'
import AppBarChart from '@/components/ui/AppBarChart.vue'
import AppHeatmap from '@/components/ui/AppHeatmap.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatNumber, formatRate } from '@/utils/format'
import { downloadBlob } from '@/utils/csv'

const ui = useUiStore()
const data = ref<TrafficAnalyticsView | null>(null)
const loading = ref(true)
const error = ref('')
const range = ref('7d')
const from = ref('')
const to = ref('')
const granularity = ref('day')
const userId = ref('')
const instanceId = ref('')
const anomalyRatio = ref(3)
const minBytes = ref(1048576)
const users = ref<ClientUser[]>([])
const instances = ref<Array<{ id: string; name: string }>>([])
const exporting = ref(false)

const series = computed(() => {
  const rows = data.value?.series || []
  return [
    { name: 'Download', tone: 'primary' as const, points: rows.map((p) => ({ label: formatDateTime(p.bucket_start).slice(5, 16), value: p.rx_bytes })) },
    { name: 'Upload', tone: 'secondary' as const, points: rows.map((p) => ({ label: formatDateTime(p.bucket_start).slice(5, 16), value: p.tx_bytes })) },
  ]
})
const userBars = computed(() => (data.value?.top_users || []).map((u) => ({ label: u.name.slice(0, 10), value: u.total_bytes })))
const instanceBars = computed(() => (data.value?.top_instances || []).map((u) => ({ label: u.name.slice(0, 10), value: u.total_bytes })))

function queryRange(): { from?: string; to?: string } {
  const now = new Date()
  if (range.value === 'today') { const d = new Date(now); d.setHours(0, 0, 0, 0); return { from: d.toISOString(), to: now.toISOString() } }
  if (range.value === '7d') return { from: new Date(now.getTime() - 7 * 86400000).toISOString(), to: now.toISOString() }
  if (range.value === '30d') return { from: new Date(now.getTime() - 30 * 86400000).toISOString(), to: now.toISOString() }
  if (range.value === '90d') return { from: new Date(now.getTime() - 90 * 86400000).toISOString(), to: now.toISOString() }
  if (range.value === 'custom' && from.value && to.value) return { from: new Date(from.value).toISOString(), to: new Date(to.value).toISOString() }
  return {}
}
async function load() {
  loading.value = true; error.value = ''
  try {
    const r = queryRange()
    data.value = await api.get<TrafficAnalyticsView>('/analytics/traffic', { query: { ...r, granularity: granularity.value, user_id: userId.value, instance_id: instanceId.value, anomaly_ratio: anomalyRatio.value, min_bytes: minBytes.value } })
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadReference() {
  try { users.value = (await api.get<{ items: ClientUser[] }>('/users', { query: { limit: 200 } })).items || [] } catch { users.value = [] }
  try { instances.value = ((await api.get<InstanceList>('/instances', { query: { limit: 200 } })).items || []).map((i) => ({ id: i.instance.id, name: i.instance.name })) } catch { instances.value = [] }
}
async function exportUsage(format: 'csv' | 'json') {
  exporting.value = true
  try {
    const r = queryRange()
    const resp = await api.blob('/usage/export', { query: { format, from: r.from, to: r.to, user_id: userId.value, instance_id: instanceId.value } })
    downloadBlob(resp.blob, `traffic-usage.${format}`)
    ui.success('Usage exported')
  } catch (err) { ui.error('Export failed', errorMessage(err)) } finally { exporting.value = false }
}
onMounted(async () => { await loadReference(); await load() })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Traffic analytics</h1><div class="page-subtitle">Real accepted traffic from M7 accounting data: totals, rates, rankings, heatmap, deterministic forecast and explainable anomalies.</div></div>
      <div class="row">
        <button type="button" class="btn btn-sm" :disabled="exporting" @click="exportUsage('csv')">Export CSV</button>
        <button type="button" class="btn btn-sm" :disabled="exporting" @click="exportUsage('json')">Export JSON</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card mb-4"><div class="card-body filter-bar">
      <div class="form-field"><label for="an-range">Range</label><select id="an-range" v-model="range" class="select select-sm" @change="load"><option value="today">Today</option><option value="7d">Last 7 days</option><option value="30d">Last 30 days</option><option value="90d">Last 90 days</option><option value="custom">Custom</option></select></div>
      <template v-if="range === 'custom'"><div class="form-field"><label for="an-from">From</label><input id="an-from" v-model="from" type="datetime-local" class="input input-sm" /></div><div class="form-field"><label for="an-to">To</label><input id="an-to" v-model="to" type="datetime-local" class="input input-sm" /></div></template>
      <div class="form-field"><label for="an-gran">Granularity</label><select id="an-gran" v-model="granularity" class="select select-sm" @change="load"><option value="day">Daily</option><option value="hour">Hourly</option></select></div>
      <div class="form-field"><label for="an-user">User</label><select id="an-user" v-model="userId" class="select select-sm" @change="load"><option value="">All users</option><option v-for="u in users" :key="u.id" :value="u.id">{{ u.username }}</option></select></div>
      <div class="form-field"><label for="an-inst">Instance</label><select id="an-inst" v-model="instanceId" class="select select-sm" @change="load"><option value="">All instances</option><option v-for="i in instances" :key="i.id" :value="i.id">{{ i.name }}</option></select></div>
      <div class="form-field"><label for="an-ratio">Anomaly ratio</label><input id="an-ratio" v-model.number="anomalyRatio" type="number" min="1.5" max="100" step="0.5" class="input input-sm" /></div>
      <div class="form-field"><label for="an-min">Min anomaly bytes</label><input id="an-min" v-model.number="minBytes" type="number" min="1" class="input input-sm" /></div>
      <button type="button" class="btn btn-sm btn-primary" @click="load">Apply</button>
    </div></div>

    <AppSkeleton v-if="loading && !data" :rows="6" />
    <template v-else-if="data">
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Total traffic</div><div class="kpi-value">{{ formatBytes(data.total_bytes) }}</div><div class="kpi-meta">Upload {{ formatBytes(data.upload_bytes) }} · Download {{ formatBytes(data.download_bytes) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Real-time rates (60s)</div><div class="kpi-value">{{ formatRate(data.current_download_bytes_per_second) }}</div><div class="kpi-meta">Download · Upload {{ formatRate(data.current_upload_bytes_per_second) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Peak / average</div><div class="kpi-value">{{ formatRate(data.peak_bytes_per_second) }}</div><div class="kpi-meta">Average {{ formatRate(data.average_bytes_per_second) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Projected monthly</div><div class="kpi-value">{{ formatBytes(data.forecast.projected_monthly_bytes) }}</div><div class="kpi-meta">Estimate only · {{ data.forecast.observed_days }} observed day(s)</div></div>
      </div>

      <div class="card mb-4"><div class="card-header"><h2>Historical traffic</h2><span class="small muted">{{ data.granularity }} buckets · {{ formatDateTime(data.from) }} — {{ formatDateTime(data.to) }}</span></div><div class="card-body"><AppLineChart :series="series" :format-value="formatBytes" y-label="Traffic bytes" /></div></div>

      <div class="grid grid-2 mb-4">
        <div class="card"><div class="card-header"><h2>Top users</h2></div><div class="card-body"><AppBarChart v-if="userBars.length" :items="userBars" :format-value="formatBytes" /><div v-else class="empty-state">No user traffic in range</div>
          <div class="table-wrap mt-2"><table class="table"><thead><tr><th>User</th><th class="right">Upload</th><th class="right">Download</th><th class="right">Total</th><th class="right">Share</th></tr></thead><tbody>
            <tr v-for="u in data.top_users" :key="u.id"><td><router-link :to="`/users/${u.id}`">{{ u.name }}</router-link></td><td class="right">{{ formatBytes(u.tx_bytes) }}</td><td class="right">{{ formatBytes(u.rx_bytes) }}</td><td class="right">{{ formatBytes(u.total_bytes) }}</td><td class="right">{{ formatNumber(u.share * 100) }}%</td></tr>
          </tbody></table></div>
        </div></div>
        <div class="card"><div class="card-header"><h2>Top instances</h2></div><div class="card-body"><AppBarChart v-if="instanceBars.length" :items="instanceBars" :format-value="formatBytes" /><div v-else class="empty-state">No instance traffic in range</div>
          <div class="table-wrap mt-2"><table class="table"><thead><tr><th>Instance</th><th class="right">Upload</th><th class="right">Download</th><th class="right">Total</th></tr></thead><tbody>
            <tr v-for="i in data.top_instances" :key="i.id"><td>{{ i.name }}</td><td class="right">{{ formatBytes(i.tx_bytes) }}</td><td class="right">{{ formatBytes(i.rx_bytes) }}</td><td class="right">{{ formatBytes(i.total_bytes) }}</td></tr>
            <tr v-if="data.top_instances.length === 0"><td colspan="4" class="table-empty">No data</td></tr>
          </tbody></table></div>
        </div></div>
      </div>

      <div class="grid grid-2 mb-4">
        <div class="card"><div class="card-header"><h2>Traffic heatmap (UTC)</h2><span class="small muted">Weekday × hour</span></div><div class="card-body"><AppHeatmap :cells="data.heatmap" /></div></div>
        <div class="card"><div class="card-header"><h2>Forecast & method</h2></div><div class="card-body stack-sm">
          <div class="row-between"><span>Observed days</span><strong>{{ data.forecast.observed_days }}</strong></div>
          <div class="row-between"><span>Average per day</span><strong>{{ formatBytes(data.forecast.average_bytes_per_day) }}</strong></div>
          <div class="row-between"><span>Projected monthly</span><strong>{{ formatBytes(data.forecast.projected_monthly_bytes) }}</strong></div>
          <div class="alert-banner"><strong>Estimate, not guarantee.</strong> {{ data.forecast.assumptions }}</div>
          <div class="small muted">Method: {{ data.forecast.method }}. Per-user quota exhaustion forecasts are available on each user detail page.</div>
        </div></div>
      </div>

      <div class="card"><div class="card-header"><h2>Explainable anomalies</h2><span class="small muted">Rule-based comparison against 3-bucket baseline; never auto-punishes users</span></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Bucket</th><th>Type</th><th class="right">Observed</th><th class="right">Baseline</th><th class="right">Ratio</th><th>Severity</th><th>Evidence</th></tr></thead><tbody>
          <tr v-for="(a, idx) in data.anomalies" :key="idx"><td class="small">{{ formatDateTime(a.bucket) }}</td><td>{{ a.type }}</td><td class="right">{{ formatBytes(a.value_bytes) }}</td><td class="right">{{ formatBytes(a.baseline_bytes) }}</td><td class="right">{{ a.ratio }}×</td><td><AppBadge :status="a.severity" :tone="a.severity === 'critical' ? 'danger' : 'warning'" /></td><td class="small">{{ a.evidence }}</td></tr>
          <tr v-if="data.anomalies.length === 0"><td colspan="7" class="table-empty">No anomalies detected for the configured ratio/threshold</td></tr>
        </tbody></table></div>
      </div>
    </template>
  </div>
</template>