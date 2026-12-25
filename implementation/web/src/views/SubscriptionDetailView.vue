<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { AuditEvent, Subscription } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

const route = useRoute()
const auth = useAuthStore()
const ui = useUiStore()
const id = computed(() => String(route.params.id || ''))
const sub = ref<Subscription | null>(null)
const loading = ref(true)
const error = ref('')
const renderFormat = ref('uri')
const renderText = ref('')
const renderLoading = ref(false)
const audit = ref<AuditEvent[]>([])

const editOpen = ref(false)
const editForm = ref({ formats: [] as string[], expires_at: '', clear_expires_at: false })
const editError = ref('')

const secretOpen = ref(false)
const secretValue = ref('')
const secretUrl = ref('')

const qrUrl = computed(() => `/api/v1/subscriptions/${id.value}/render/qr?format=uri&t=${encodeURIComponent(sub.value?.updated_at || '')}`)
const tokenPrefix = computed(() => sub.value?.token_prefix || '')

async function load() {
  loading.value = true; error.value = ''
  try {
    sub.value = await api.get<Subscription>(`/subscriptions/${id.value}`)
    if (sub.value.formats.includes(renderFormat.value) === false && sub.value.formats.length) renderFormat.value = sub.value.formats[0]
    await loadRender()
    if (auth.can('audit:read')) {
      try { audit.value = (await api.get<{ items: AuditEvent[] }>('/audit-events', { query: { resource_type: 'subscription', resource_id: id.value, limit: 50 } })).items || [] } catch { audit.value = [] }
    }
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadRender() {
  if (!sub.value || !sub.value.formats.includes(renderFormat.value)) { renderText.value = ''; return }
  renderLoading.value = true
  try { renderText.value = await api.text(`/subscriptions/${id.value}/render`, { query: { format: renderFormat.value } }) } catch (err) { renderText.value = ''; ui.error('Render failed', errorMessage(err)) } finally { renderLoading.value = false }
}
function downloadRender() {
  if (!renderText.value) return
  const ext = ['clash', 'mihomo'].includes(renderFormat.value) ? 'yaml' : renderFormat.value === 'uri' ? 'txt' : 'json'
  const blob = new Blob([renderText.value], { type: 'text/plain' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a'); link.href = url; link.download = `subscription.${ext}`; document.body.appendChild(link); link.click(); link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
function copyRender() { navigator.clipboard?.writeText(renderText.value).then(() => ui.success('Configuration copied')).catch(() => ui.info('Copy unavailable')) }
function openEdit() {
  if (!sub.value) return
  editError.value = ''
  editForm.value = { formats: [...sub.value.formats], expires_at: sub.value.expires_at ? new Date(sub.value.expires_at).toISOString().slice(0, 16) : '', clear_expires_at: false }
  editOpen.value = true
}
async function saveEdit() {
  if (!sub.value) return
  editError.value = ''
  const body: any = { formats: editForm.value.formats }
  if (editForm.value.clear_expires_at) body.clear_expires_at = true
  else if (editForm.value.expires_at) body.expires_at = new Date(editForm.value.expires_at).toISOString()
  try {
    await api.patch(`/subscriptions/${sub.value.id}`, body, { headers: { 'If-Match': `"${sub.value.version}"` } })
    editOpen.value = false; ui.success('Subscription updated'); await load()
  } catch (err) { editError.value = errorMessage(err) }
}
async function rotate() {
  if (!sub.value) return
  const ok = await ui.confirm({ title: 'Rotate subscription', message: `Rotate token for this subscription?`, resource: sub.value.token_prefix, impact: 'Old public link stops working immediately; expiry is preserved.', danger: true, confirmLabel: 'Rotate token' })
  if (!ok) return
  try {
    const result = await api.post<any>(`/subscriptions/${sub.value.id}/rotate`, {}, { headers: { 'If-Match': `"${sub.value.version}"` } })
    secretValue.value = result.token || ''; secretUrl.value = result.url_path || ''; secretOpen.value = true; await load()
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function revoke() {
  if (!sub.value) return
  const ok = await ui.confirm({ title: 'Revoke subscription', message: 'Revoke this subscription?', resource: sub.value.token_prefix, impact: 'Public delivery fails closed immediately; the record remains for audit.', danger: true, confirmLabel: 'Revoke' })
  if (!ok) return
  try { await api.delete(`/subscriptions/${sub.value.id}`); ui.success('Subscription revoked'); await load() } catch (err) { ui.error('Revoke failed', errorMessage(err)) }
}
function copySecret() { navigator.clipboard?.writeText(secretValue.value).then(() => ui.success('Token copied')).catch(() => ui.info('Copy unavailable')) }

onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Subscription</h1><div class="page-subtitle">Metadata, token prefix, formats, rendering, QR and lifecycle history.</div></div>
      <div class="row">
        <router-link to="/subscriptions" class="btn">Back to subscriptions</router-link>
        <button v-if="auth.can('subscription:write') && sub?.status === 'active'" type="button" class="btn" @click="openEdit">Edit formats/expiry</button>
        <button v-if="auth.can('subscription:write') && sub?.status === 'active'" type="button" class="btn" @click="rotate">Rotate token</button>
        <button v-if="auth.can('subscription:write') && sub?.status === 'active'" type="button" class="btn btn-danger" @click="revoke">Revoke</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !sub" :rows="5" />
    <template v-else-if="sub">
      <div class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Metadata</h2><AppBadge :status="sub.status" /></div><div class="card-body">
          <dl class="kv-list">
            <dt>Subscription ID</dt><dd class="mono">{{ sub.id }}</dd>
            <dt>User</dt><dd><router-link :to="`/users/${sub.user_id}`">{{ sub.user_id }}</router-link></dd>
            <dt>Access profile</dt><dd class="mono">{{ sub.access_profile_id }}</dd>
            <dt>Token prefix</dt><dd class="mono">{{ tokenPrefix }}</dd>
            <dt>Formats</dt><dd><span v-for="f in sub.formats" :key="f" class="tag">{{ f }}</span></dd>
            <dt>Independent expiry</dt><dd>{{ formatDateTime(sub.expires_at) }}</dd>
            <dt>Fetch count</dt><dd>{{ sub.fetch_count }}</dd>
            <dt>Last fetched</dt><dd>{{ formatDateTime(sub.last_fetched_at) }}</dd>
            <dt>Rotated</dt><dd>{{ formatDateTime(sub.rotated_at) }}</dd>
            <dt>Created / updated</dt><dd>{{ formatDateTime(sub.created_at) }} / {{ formatDateTime(sub.updated_at) }}</dd>
            <dt>Version</dt><dd>{{ sub.version }}</dd>
          </dl>
          <div class="alert-banner mt-3">The full token/HMAC is never stored or displayed. Only the non-secret prefix is shown; rotate to issue a new one-time token.</div>
        </div></div>
        <div class="card"><div class="card-header"><h2>QR code</h2><span class="small muted">Generated locally by the server</span></div><div class="card-body center">
          <img :src="qrUrl" alt="Subscription URI QR code" width="256" height="256" class="qr-image" />
          <p class="small muted mt-2">QR payload is the rendered URI text. Scan only if the public subscription link is active.</p>
        </div></div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Render preview</h2><div class="row"><select v-model="renderFormat" class="select select-sm" @change="loadRender"><option v-for="f in sub.formats" :key="f" :value="f">{{ f }}</option></select><button type="button" class="btn btn-sm" :disabled="renderLoading || !renderText" @click="copyRender">Copy</button><button type="button" class="btn btn-sm" :disabled="!renderText" @click="downloadRender">Download</button></div></div>
        <div class="card-body"><pre class="code-block">{{ renderLoading ? 'Rendering…' : (renderText || 'Format not enabled or configuration not renderable.') }}</pre></div>
        <div class="card-body small muted">Rendering uses the same server renderer as public delivery and enforces status, user expiry, quota, gaps, instance links and credential recoverability. It never emits insecure TLS flags. Full subscription URLs are only displayed once at create/rotate time; this preview requires an authenticated admin session.</div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Lifecycle history</h2></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Time</th><th>Action</th><th>Outcome</th><th>Actor</th></tr></thead><tbody>
          <tr v-for="ev in audit" :key="ev.id"><td class="small">{{ formatDateTime(ev.ts) }}</td><td>{{ ev.action }}</td><td><AppBadge :status="ev.outcome" :tone="ev.outcome === 'success' ? 'success' : 'danger'" /></td><td class="small mono">{{ ev.actor_id || ev.actor_type }}</td></tr>
          <tr v-if="audit.length === 0"><td colspan="4" class="table-empty">No subscription audit events available or audit permission is missing</td></tr>
        </tbody></table></div>
        <div class="card-body small muted">Last updated {{ formatRelative(sub.updated_at) }}.</div>
      </div>
    </template>

    <AppModal :open="editOpen" title="Edit subscription" size="md" @close="editOpen = false">
      <div v-if="editError" class="alert-banner danger mb-3">{{ editError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label>Enabled formats</label><div class="row"><label v-for="f in ['uri','clash','singbox','json','xray','singbox-full','mihomo']" :key="f" class="checkbox-row"><input v-model="editForm.formats" type="checkbox" :value="f" />{{ f }}</label></div><span class="form-help">Native formats: xray (complete Xray JSON), singbox-full (complete sing-box JSON), mihomo (complete Mihomo YAML). Legacy formats remain available for compatibility.</span></div>
        <div class="form-field"><label for="edit-exp">Expiry</label><input id="edit-exp" v-model="editForm.expires_at" type="datetime-local" class="input" :disabled="editForm.clear_expires_at" /></div>
        <label class="checkbox-row"><input v-model="editForm.clear_expires_at" type="checkbox" /> Clear independent expiry</label>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="editForm.formats.length === 0" @click="saveEdit">Save changes</button></template>
    </AppModal>

    <AppModal :open="secretOpen" title="Rotated subscription token (shown once)" size="sm" @close="secretOpen = false">
      <div class="alert-banner warning mb-3">Store this token securely now. It cannot be retrieved later.</div>
      <dl class="kv-list"><dt>Token</dt><dd class="mono">{{ secretValue }}</dd><dt>Path</dt><dd class="mono">{{ secretUrl }}</dd></dl>
      <template #footer><button type="button" class="btn" @click="copySecret">Copy</button><button type="button" class="btn btn-primary" @click="secretOpen = false; secretValue = ''; secretUrl = ''">Done</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.qr-image { max-width: 100%; height: auto; border: 1px solid var(--color-border); border-radius: 10px; background: #fff; padding: 10px; }
</style>