<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AccessProfile, InstanceList, InstanceView } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const profiles = ref<AccessProfile[]>([])
const instances = ref<InstanceView[]>([])
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const editOpen = ref(false)
const editing = ref<AccessProfile | null>(null)
const formError = ref('')
const formatsAll = ['uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo']
const form = ref({
  name: '',
  description: '',
  templateText: '',
  formats: [...formatsAll] as string[],
  instance_ids: [] as string[],
  is_default: false,
  bandwidthUpMbps: 0,
  bandwidthDownMbps: 0,
})

const liveInstances = computed(() => instances.value.filter((i) => i.instance.status !== 'decommissioned'))
const hasInstances = computed(() => liveInstances.value.length > 0)

function instanceName(id: string) {
  return instances.value.find((i) => i.instance.id === id)?.instance.name || id.slice(0, 8)
}
function defaultTemplate() {
  const host = typeof window !== 'undefined' && window.location.hostname ? window.location.hostname : 'vpn.example.com'
  return JSON.stringify({ name: 'edge', server: host, alpn: ['h3'] }, null, 2)
}
async function load() {
  loading.value = true; error.value = ''
  try {
    const [p, inst] = await Promise.all([
      api.get<{ items: AccessProfile[] }>('/access-profiles'),
      api.get<InstanceList>('/instances', { query: { limit: 200 } }),
    ])
    profiles.value = p.items || []
    instances.value = inst.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() {
  editing.value = null; formError.value = ''
  const only = liveInstances.value.length === 1 ? [liveInstances.value[0].instance.id] : []
  form.value = { name: '', description: '', templateText: defaultTemplate(), formats: [...formatsAll], instance_ids: only, is_default: false, bandwidthUpMbps: 0, bandwidthDownMbps: 0 }
  editOpen.value = true
}
function openEdit(profile: AccessProfile) {
  editing.value = profile; formError.value = ''
  const template: any = profile.client_template || {}
  form.value = {
    name: profile.name,
    description: profile.description || '',
    templateText: JSON.stringify(template, null, 2),
    formats: [...(profile.subscription_formats || [])],
    instance_ids: [...(profile.instance_ids || [])],
    is_default: !!profile.is_default,
    bandwidthUpMbps: Number(template.bandwidth_up_mbps) || 0,
    bandwidthDownMbps: Number(template.bandwidth_down_mbps) || 0,
  }
  editOpen.value = true
}
function toggleInstance(id: string) {
  form.value.instance_ids = form.value.instance_ids.includes(id)
    ? form.value.instance_ids.filter((x) => x !== id)
    : [...form.value.instance_ids, id]
}
async function saveProfile() {
  formError.value = ''
  if (!form.value.name.trim()) { formError.value = 'Name is required'; return }
  if (form.value.formats.length === 0) { formError.value = 'Select at least one subscription format'; return }
  if (form.value.instance_ids.length === 0) { formError.value = 'Link at least one Hysteria instance so subscriptions can render'; return }
  let template: any
  try { template = JSON.parse(form.value.templateText) } catch { formError.value = 'Client template must be valid JSON'; return }
  if (!template || typeof template !== 'object' || Array.isArray(template)) { formError.value = 'Client template must be a JSON object'; return }
  const up = Number(form.value.bandwidthUpMbps) || 0
  const down = Number(form.value.bandwidthDownMbps) || 0
  if (up < 0 || down < 0 || up > 100000 || down > 100000) { formError.value = 'Bandwidth hints must be between 0 and 100000 Mbps'; return }
  if ((up > 0) !== (down > 0)) { formError.value = 'Set both upload and download bandwidth hints, or leave both at 0'; return }
  if (up > 0) {
    template.bandwidth_up_mbps = up
    template.bandwidth_down_mbps = down
  } else {
    delete template.bandwidth_up_mbps
    delete template.bandwidth_down_mbps
  }
  saving.value = true
  try {
    const body = {
      name: form.value.name.trim(),
      description: form.value.description,
      client_template: template,
      subscription_formats: form.value.formats,
      instance_ids: form.value.instance_ids,
      is_default: form.value.is_default,
    }
    if (editing.value) await api.patch(`/access-profiles/${editing.value.id}`, body, { headers: { 'If-Match': `"${editing.value.version}"` } })
    else await api.post('/access-profiles', body)
    editOpen.value = false
    ui.success(editing.value ? 'Access profile updated' : 'Access profile created')
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function removeProfile(profile: AccessProfile) {
  const ok = await ui.confirm({ title: 'Delete access profile', message: `Delete access profile “${profile.name}”?`, resource: profile.name, impact: 'Users must be moved to another access profile; existing users referencing it may block deletion.', danger: true, confirmLabel: 'Delete profile' })
  if (!ok) return
  try { await api.delete(`/access-profiles/${profile.id}`); ui.success('Access profile deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Access profiles</h1><div class="page-subtitle">Shared client template, subscription formats and linked Hysteria 2 instances. Required before creating client users or subscriptions.</div></div>
      <div class="row">
        <router-link to="/instances" class="btn">Instances</router-link>
        <button v-if="auth.can('profile:write')" type="button" class="btn btn-primary" @click="openCreate">New access profile</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div v-if="!loading && !hasInstances" class="alert-banner warning mb-3">
      No Hysteria 2 instance exists yet. Create an instance on the
      <router-link to="/instances">Instances</router-link> page first, then link it here; otherwise subscriptions show “subscription has no linked instances”.
    </div>
    <AppSkeleton v-if="loading && profiles.length === 0" :rows="4" />
    <div v-else class="grid grid-2">
      <div v-for="profile in profiles" :key="profile.id" class="card">
        <div class="card-header">
          <h2>{{ profile.name }} <span v-if="profile.is_default" class="tag">default</span></h2>
          <AppBadge :status="`v${profile.version}`" />
        </div>
        <div class="card-body">
          <p class="small muted mb-2">{{ profile.description || 'No description' }}</p>
          <dl class="kv-list">
            <dt>Linked instances</dt>
            <dd>
              <span v-for="id in profile.instance_ids" :key="id" class="tag">{{ instanceName(id) }}</span>
              <span v-if="!profile.instance_ids?.length" class="small danger-text">none — subscriptions cannot render</span>
            </dd>
            <dt>Formats</dt>
            <dd><span v-for="f in profile.subscription_formats" :key="f" class="tag">{{ f }}</span><span v-if="!profile.subscription_formats?.length">—</span></dd>
            <dt>Client template</dt>
            <dd><code class="small">{{ JSON.stringify(profile.client_template || {}) }}</code></dd>
            <dt>Updated</dt>
            <dd>{{ formatDateTime(profile.updated_at) }}</dd>
          </dl>
        </div>
        <div class="card-body row">
          <button v-if="auth.can('profile:write')" type="button" class="btn btn-sm btn-primary" @click="openEdit(profile)">Edit / link instances</button>
          <button v-if="auth.can('profile:write')" type="button" class="btn btn-sm btn-danger" @click="removeProfile(profile)">Delete</button>
        </div>
      </div>
      <div v-if="profiles.length === 0" class="card"><div class="empty-state"><div class="empty-title">No access profiles yet</div><div>Create an access profile, link at least one Hysteria instance, then create users and subscriptions.</div></div></div>
    </div>

    <AppModal :open="editOpen" :title="editing ? 'Edit access profile' : 'New access profile'" size="lg" @close="editOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="alert-banner mb-3" v-if="!hasInstances">
        No active Hysteria instance exists. Create one on the <router-link to="/instances">Instances</router-link> page first.
      </div>
      <div class="form-grid">
        <div class="form-field"><label for="ap-name">Name</label><input id="ap-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="ap-default">Default profile</label><label class="checkbox-row"><input id="ap-default" v-model="form.is_default" type="checkbox" />Mark as default for new users</label></div>
        <div class="form-field full"><label for="ap-desc">Description</label><textarea id="ap-desc" v-model="form.description" class="textarea" maxlength="500" /></div>
        <div class="form-field full">
          <label>Linked Hysteria 2 instances (required)</label>
          <div class="instance-list">
            <label v-for="inst in liveInstances" :key="inst.instance.id" class="checkbox-row instance-row">
              <input type="checkbox" :checked="form.instance_ids.includes(inst.instance.id)" @change="toggleInstance(inst.instance.id)" />
              <span class="strong">{{ inst.instance.name }}</span>
              <span class="small muted">({{ inst.instance.status }}{{ inst.config ? ` · gen ${inst.config.generation}` : '' }})</span>
            </label>
            <div v-if="liveInstances.length === 0" class="small muted">No instances available</div>
          </div>
        </div>
        <div class="form-field full">
          <label>Subscription formats</label>
          <div class="row">
            <label v-for="f in formatsAll" :key="f" class="checkbox-row"><input v-model="form.formats" type="checkbox" :value="f" />{{ f }}</label>
          </div>
        </div>
        <div class="form-field full">
          <label for="ap-template">Client template (JSON object)</label>
          <textarea id="ap-template" v-model="form.templateText" class="textarea mono" rows="7" />
          <span class="form-help">Allowed keys: name, server, sni, alpn, pin_sha256, bandwidth_up_mbps, bandwidth_down_mbps. For self-signed instance certificates, add pin_sha256 with the instance certificate SHA-256 fingerprint. Bandwidth hints are optional explicit client upload/download Mbps values; Cartesian native variants emit BBR standard/conservative/aggressive, Xray-only Reno, and Brutal only when both hints are set and the server does not ignore client bandwidth. Active applied hopping profiles add hopping combinations with exact range/interval; Gecko/Salamander and ECH are matched to server settings. Open a subscription detail page for full non-secret variant diagnostics and exact-representation warnings.</span>
        </div>
        <div class="form-field">
          <label for="ap-bw-up">Client upload hint (Mbps, optional)</label>
          <input id="ap-bw-up" v-model.number="form.bandwidthUpMbps" type="number" min="0" max="100000" class="input" />
          <span class="form-help">Used only for the optional Brutal variant. Never guessed; leave 0 to omit Brutal.</span>
        </div>
        <div class="form-field">
          <label for="ap-bw-down">Client download hint (Mbps, optional)</label>
          <input id="ap-bw-down" v-model.number="form.bandwidthDownMbps" type="number" min="0" max="100000" class="input" />
          <span class="form-help">Must be set together with upload. Direction is relative to the client.</span>
        </div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving || !hasInstances" @click="saveProfile">{{ saving ? 'Saving…' : 'Save access profile' }}</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.instance-list { border: 1px solid var(--color-border); border-radius: 8px; padding: 6px; max-height: 220px; overflow-y: auto; }
.instance-row { padding: 6px; border-bottom: 1px solid var(--color-border); }
.danger-text { color: var(--color-danger, #b91c1c); }
</style>
