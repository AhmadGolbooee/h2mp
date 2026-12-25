<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { NotificationChannel, NotificationDelivery } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const channels = ref<NotificationChannel[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)

const formOpen = ref(false)
const formError = ref('')
const editing = ref<NotificationChannel | null>(null)
const form = ref({
  name: '', type: 'webhook', url: '', secret: '', enabled: true,
  event_types: '', min_severity: 'warning',
})

const deliveriesOpen = ref(false)
const deliveriesTarget = ref<NotificationChannel | null>(null)
const deliveries = ref<NotificationDelivery[]>([])
const deliveriesLoading = ref(false)

function parseConfig(raw: string): Record<string, any> {
  try { const v = JSON.parse(raw || '{}'); return v && typeof v === 'object' ? v : {} } catch { return {} }
}
function parseEvents(raw: string): string[] {
  try { const v = JSON.parse(raw || '[]'); return Array.isArray(v) ? v : [] } catch { return [] }
}

async function load() {
  loading.value = true; error.value = ''
  try {
    const r = await api.get<{ items: NotificationChannel[] }>('/notification-channels', { query: { limit: 200 } })
    channels.value = r.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}

function openCreate() {
  editing.value = null
  form.value = { name: '', type: 'webhook', url: '', secret: '', enabled: true, event_types: '', min_severity: 'warning' }
  formError.value = ''
  formOpen.value = true
}
function openEdit(channel: NotificationChannel) {
  editing.value = channel
  const cfg = parseConfig(channel.config)
  form.value = {
    name: channel.name, type: channel.type || 'webhook', url: String(cfg.url || ''),
    secret: '', enabled: channel.enabled, event_types: parseEvents(channel.event_types).join(', '),
    min_severity: channel.min_severity || 'warning',
  }
  formError.value = ''
  formOpen.value = true
}

async function save() {
  formError.value = ''
  if (!form.value.name.trim()) { formError.value = 'Name is required'; return }
  if (!form.value.url.trim()) { formError.value = 'Webhook URL is required'; return }
  const eventTypes = form.value.event_types.split(',').map((v) => v.trim()).filter(Boolean)
  const body: Record<string, any> = {
    name: form.value.name.trim(),
    type: 'webhook',
    config: { url: form.value.url.trim() },
    enabled: form.value.enabled,
    event_types: eventTypes,
    min_severity: form.value.min_severity,
  }
  if (form.value.secret.trim()) body.secret = form.value.secret.trim()
  busy.value = true
  try {
    if (editing.value) {
      await api.patch(`/notification-channels/${editing.value.id}`, body)
      ui.success('Notification channel updated')
    } else {
      await api.post('/notification-channels', body)
      ui.success('Notification channel created', 'The webhook signing secret is stored encrypted and never returned.')
    }
    form.value.secret = ''
    formOpen.value = false
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}

async function testChannel(channel: NotificationChannel) {
  busy.value = true
  try {
    const delivery = await api.post<NotificationDelivery>(`/notification-channels/${channel.id}/test`)
    ui.success('Test notification queued', `Delivery status: ${delivery.status}${delivery.last_error ? ' - ' + delivery.last_error : ''}`)
    await load()
  } catch (err) { ui.error('Test failed', errorMessage(err)) } finally { busy.value = false }
}

async function removeChannel(channel: NotificationChannel) {
  const ok = await ui.confirm({
    title: 'Delete notification channel',
    message: `Delete channel "${channel.name}"?`,
    resource: channel.id,
    impact: 'The channel and its encrypted secret are removed. Existing delivery history is retained. This action is audited.',
    danger: true,
    confirmLabel: 'Delete channel',
  })
  if (!ok) return
  busy.value = true
  try {
    await api.delete(`/notification-channels/${channel.id}`)
    ui.success('Notification channel deleted')
    await load()
  } catch (err) { ui.error('Delete failed', errorMessage(err)) } finally { busy.value = false }
}

async function openDeliveries(channel: NotificationChannel) {
  deliveriesTarget.value = channel
  deliveries.value = []
  deliveriesOpen.value = true
  deliveriesLoading.value = true
  try {
    const r = await api.get<{ items: NotificationDelivery[] }>(`/notification-channels/${channel.id}/deliveries`, { query: { limit: 100 } })
    deliveries.value = r.items || []
  } catch (err) { ui.error('Unable to load deliveries', errorMessage(err)) } finally { deliveriesLoading.value = false }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Notification channels</h1><div class="page-subtitle">External webhook channels for alert delivery. URLs are validated (public HTTPS by default), signing secrets are write-only and envelope-encrypted, and delivery history is redacted.</div></div>
      <div class="row">
        <router-link to="/alerts" class="btn">Alerts</router-link>
        <button type="button" class="btn" :disabled="loading" @click="load">Refresh</button>
        <button v-if="auth.can('alert:write')" type="button" class="btn btn-primary" @click="openCreate">Add webhook channel</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && channels.length === 0" :rows="4" />
    <div v-else class="card">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Name</th><th>Type</th><th>Endpoint</th><th>Severity</th><th>Events</th><th>Enabled</th><th>Last delivery</th><th>Actions</th></tr></thead>
        <tbody>
          <tr v-for="c in channels" :key="c.id">
            <td><span class="strong">{{ c.name }}</span><div class="small muted mono">{{ c.id.slice(0, 8) }}</div></td>
            <td><span class="tag">{{ c.type }}</span></td>
            <td class="small mono">{{ parseConfig(c.config).url || '-' }}</td>
            <td><AppBadge :status="c.min_severity" /></td>
            <td class="small">{{ parseEvents(c.event_types).length ? parseEvents(c.event_types).join(', ') : 'all' }}</td>
            <td><AppBadge :tone="c.enabled ? 'success' : 'neutral'" :label="c.enabled ? 'enabled' : 'disabled'" /></td>
            <td class="small muted">
              <span v-if="c.last_success_at">ok {{ formatRelative(c.last_success_at) }}</span>
              <span v-if="c.last_failure_at"> / fail {{ formatRelative(c.last_failure_at) }}</span>
              <span v-if="!c.last_success_at && !c.last_failure_at">never</span>
            </td>
            <td><div class="row gap-1">
              <button v-if="auth.can('alert:write')" type="button" class="btn btn-sm" :disabled="busy" @click="testChannel(c)">Test</button>
              <button type="button" class="btn btn-sm" @click="openDeliveries(c)">Deliveries</button>
              <button v-if="auth.can('alert:write')" type="button" class="btn btn-sm" @click="openEdit(c)">Edit</button>
              <button v-if="auth.can('alert:write')" type="button" class="btn btn-sm btn-danger" :disabled="busy" @click="removeChannel(c)">Delete</button>
            </div></td>
          </tr>
          <tr v-if="channels.length === 0"><td colspan="8" class="table-empty">No external notification channels configured.</td></tr>
        </tbody>
      </table></div>
      <div class="card-body small muted">Only webhook channels are enabled in this release. Signing secrets are encrypted with AES-GCM using record-bound AAD and are never returned by the API. Alert evaluation and in-app notifications continue even if an external delivery fails.</div>
    </div>

    <AppModal :open="formOpen" :title="editing ? 'Edit notification channel' : 'Add webhook channel'" size="md" @close="formOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="nc-name">Name</label><input id="nc-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="nc-url">Webhook URL</label><input id="nc-url" v-model="form.url" class="input mono" placeholder="https://hooks.example.com/h2mp" /><span class="form-help">HTTPS is required unless local webhook targets are explicitly allowed by server configuration.</span></div>
        <div class="form-field"><label for="nc-secret">Signing secret (write-only, optional)</label><input id="nc-secret" v-model="form.secret" type="password" class="input" autocomplete="new-password" :placeholder="editing ? 'Leave blank to keep existing secret' : ''" /><span class="form-help">Sent as an HMAC signature header on deliveries. Stored encrypted and never shown again.</span></div>
        <div class="form-field"><label for="nc-sev">Minimum severity</label><select id="nc-sev" v-model="form.min_severity" class="select"><option value="info">info</option><option value="warning">warning</option><option value="critical">critical</option></select></div>
        <div class="form-field"><label for="nc-events">Event types (comma-separated, empty = all)</label><input id="nc-events" v-model="form.event_types" class="input" placeholder="alert.firing, alert.resolved" /></div>
        <label class="checkbox-row small"><input v-model="form.enabled" type="checkbox" /> Enabled</label>
      </div>
      <template #footer><button type="button" class="btn" @click="formOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="save">{{ busy ? 'Saving...' : 'Save channel' }}</button></template>
    </AppModal>

    <AppModal :open="deliveriesOpen" title="Notification deliveries" size="lg" @close="deliveriesOpen = false">
      <div class="small muted mb-2">Channel: {{ deliveriesTarget?.name }}</div>
      <AppSkeleton v-if="deliveriesLoading" :rows="3" />
      <div v-else class="table-wrap"><table class="table">
        <thead><tr><th>Status</th><th>Attempts</th><th>Response</th><th>Error</th><th>Created</th><th>Delivered</th></tr></thead>
        <tbody>
          <tr v-for="d in deliveries" :key="d.id">
            <td><AppBadge :status="d.status" /></td>
            <td>{{ d.attempts }}</td>
            <td class="small">{{ d.response_status ?? '-' }}</td>
            <td class="small">{{ d.last_error || '-' }}</td>
            <td class="small">{{ formatDateTime(d.created_at) }}</td>
            <td class="small">{{ d.delivered_at ? formatDateTime(d.delivered_at) : '-' }}</td>
          </tr>
          <tr v-if="deliveries.length === 0"><td colspan="6" class="table-empty">No deliveries recorded.</td></tr>
        </tbody>
      </table></div>
      <template #footer><button type="button" class="btn" @click="deliveriesOpen = false">Close</button></template>
    </AppModal>
  </div>
</template>
