<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ServerInfo, UpdateArtifact, UpdatePlan } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const artifacts = ref<UpdateArtifact[]>([])
const plans = ref<UpdatePlan[]>([])
const servers = ref<ServerInfo[]>([])
const loading = ref(true)
const error = ref('')
const expanded = ref<string | null>(null)

const uploadOpen = ref(false)
const uploadError = ref('')
const uploadBusy = ref(false)
const uploadFile = ref<File | null>(null)
const uploadForm = ref({ public_key_hex: '', stepup_password: '', stepup_code: '' })

const planOpen = ref(false)
const planError = ref('')
const planBusy = ref(false)
const planForm = ref({
  artifact_id: '', canary_percent: 10, health_gate_seconds: 300,
  server_ids: [] as string[], stepup_password: '', stepup_code: '',
})

const abortOpen = ref(false)
const abortTarget = ref<UpdatePlan | null>(null)
const abortError = ref('')
const abortBusy = ref(false)
const abortForm = ref({ reason: 'operator_abort', stepup_password: '', stepup_code: '' })

const remoteServers = computed(() => servers.value.filter((s) => s.kind === 'remote' && s.status !== 'revoked'))

async function load() {
  loading.value = true; error.value = ''
  try {
    const [b, p, s] = await Promise.all([
      api.get<{ items: UpdateArtifact[] }>('/updates/bundles', { query: { limit: 100 } }),
      api.get<{ items: UpdatePlan[] }>('/updates/plans', { query: { limit: 100 } }),
      api.get<{ items: ServerInfo[] }>('/servers'),
    ])
    artifacts.value = b.items || []
    plans.value = p.items || []
    servers.value = s.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}

async function stepUp(password: string, code: string) {
  if (!password) throw new Error('Current password is required for step-up confirmation')
  await api.post('/auth/step-up', { current_password: password, code: code || '' })
}

function openUpload() {
  uploadForm.value = { public_key_hex: '', stepup_password: '', stepup_code: '' }
  uploadFile.value = null
  uploadError.value = ''
  uploadOpen.value = true
}

function onFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  uploadFile.value = input.files && input.files[0] ? input.files[0] : null
}

async function fileToBase64(file: File): Promise<string> {
  const buffer = await file.arrayBuffer()
  const bytes = new Uint8Array(buffer)
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(binary)
}

async function uploadBundle() {
  uploadError.value = ''
  if (!uploadForm.value.public_key_hex.trim() || uploadForm.value.public_key_hex.trim().length !== 64) {
    uploadError.value = 'Public key must be 64 lowercase hex characters'
    return
  }
  if (!uploadFile.value) { uploadError.value = 'Select a signed Agent bundle archive (.tar.gz)'; return }
  if (uploadFile.value.size > 64 * 1024 * 1024) { uploadError.value = 'Archive exceeds the 64 MiB limit'; return }
  uploadBusy.value = true
  try {
    await stepUp(uploadForm.value.stepup_password, uploadForm.value.stepup_code)
    const archive_base64 = await fileToBase64(uploadFile.value)
    await api.post('/updates/bundles', {
      public_key_hex: uploadForm.value.public_key_hex.trim().toLowerCase(),
      archive_base64,
    })
    uploadForm.value.stepup_password = ''; uploadForm.value.stepup_code = ''
    uploadOpen.value = false
    ui.success('Update bundle verified and stored', 'The Control Plane verified the signature, manifest, and Core pin before storing the archive.')
    await load()
  } catch (err) { uploadError.value = errorMessage(err) } finally { uploadBusy.value = false }
}

function openPlan(artifact?: UpdateArtifact) {
  planForm.value = {
    artifact_id: artifact ? artifact.id : (artifacts.value[0]?.id || ''),
    canary_percent: 10, health_gate_seconds: 300, server_ids: [],
    stepup_password: '', stepup_code: '',
  }
  planError.value = ''
  planOpen.value = true
}

async function createPlan() {
  planError.value = ''
  if (!planForm.value.artifact_id) { planError.value = 'Select a verified update bundle'; return }
  planBusy.value = true
  try {
    await stepUp(planForm.value.stepup_password, planForm.value.stepup_code)
    await api.post('/updates/plans', {
      artifact_id: planForm.value.artifact_id,
      canary_percent: Number(planForm.value.canary_percent),
      health_gate_seconds: Number(planForm.value.health_gate_seconds),
      server_ids: planForm.value.server_ids,
    })
    planForm.value.stepup_password = ''; planForm.value.stepup_code = ''
    planOpen.value = false
    ui.success('Update plan created', 'The canary wave has been queued; later waves advance only after health/version gates pass.')
    await load()
  } catch (err) { planError.value = errorMessage(err) } finally { planBusy.value = false }
}

function openAbort(plan: UpdatePlan) {
  abortTarget.value = plan
  abortForm.value = { reason: 'operator_abort', stepup_password: '', stepup_code: '' }
  abortError.value = ''
  abortOpen.value = true
}

async function abortPlan() {
  if (!abortTarget.value) return
  abortError.value = ''
  abortBusy.value = true
  try {
    await stepUp(abortForm.value.stepup_password, abortForm.value.stepup_code)
    await api.post(`/updates/plans/${abortTarget.value.id}/abort`, { reason: abortForm.value.reason })
    abortForm.value.stepup_password = ''; abortForm.value.stepup_code = ''
    abortOpen.value = false
    ui.success('Update plan aborted', 'Later waves are halted and queued tasks are cancelled where safe.')
    await load()
  } catch (err) { abortError.value = errorMessage(err) } finally { abortBusy.value = false }
}

function serverName(id: string) {
  const found = servers.value.find((s) => s.server_id === id)
  return found ? found.name : id.slice(0, 8)
}
function isTerminal(status: string) {
  return status === 'completed' || status === 'failed' || status === 'aborted'
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Updates</h1><div class="page-subtitle">Signed Agent-only update bundles and coordinated canary/percentage/rest wave plans. Bundles are verified against the manifest and pinned Core before storage; agents receive them only over mTLS.</div></div>
      <div class="row">
        <button type="button" class="btn" :disabled="loading" @click="load">Refresh</button>
        <button v-if="auth.can('update:apply')" type="button" class="btn" @click="openPlan()">Create update plan</button>
        <button v-if="auth.can('update:apply')" type="button" class="btn btn-primary" @click="openUpload">Upload signed bundle</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>

    <div class="tabs">
      <button type="button" class="tab" :class="{ active: true }">Bundles & plans</button>
    </div>

    <AppSkeleton v-if="loading && artifacts.length === 0 && plans.length === 0" :rows="6" />
    <div v-else class="stack">
      <div class="card">
        <div class="card-header"><h2>Verified Agent bundles</h2><span class="small muted">{{ artifacts.length }} bundle(s)</span></div>
        <div class="table-wrap"><table class="table">
          <thead><tr><th>Version</th><th>Channel</th><th>Platform</th><th>SHA-256</th><th>Size</th><th>Created</th><th>Actions</th></tr></thead>
          <tbody>
            <tr v-for="a in artifacts" :key="a.id">
              <td><span class="strong">{{ a.version }}</span><div class="small muted mono">{{ a.id.slice(0, 8) }} - {{ a.commit.slice(0, 12) }}</div></td>
              <td><span class="tag">{{ a.channel }}</span></td>
              <td>{{ a.os }}/{{ a.arch }}</td>
              <td class="mono small" :title="a.sha256">{{ a.sha256.slice(0, 16) }}...</td>
              <td>{{ formatBytes(a.size_bytes) }}</td>
              <td class="small">{{ formatDateTime(a.created_at) }}</td>
              <td><button v-if="auth.can('update:apply')" type="button" class="btn btn-sm" @click="openPlan(a)">Create plan</button></td>
            </tr>
            <tr v-if="artifacts.length === 0"><td colspan="7" class="table-empty">No signed Agent bundles uploaded yet.</td></tr>
          </tbody>
        </table></div>
      </div>

      <div class="card">
        <div class="card-header"><h2>Coordinated update plans</h2><span class="small muted">{{ plans.length }} plan(s)</span></div>
        <div class="table-wrap"><table class="table">
          <thead><tr><th>Plan</th><th>Version</th><th>Status</th><th>Wave</th><th>Targets</th><th>Updated</th><th>Actions</th></tr></thead>
          <tbody>
            <template v-for="p in plans" :key="p.id">
              <tr>
                <td class="mono small">{{ p.id.slice(0, 8) }}</td>
                <td>{{ p.version }}</td>
                <td><AppBadge :status="p.status" /></td>
                <td>{{ p.current_wave }} - {{ p.wave_policy }}</td>
                <td>{{ p.targets.length }}</td>
                <td class="small">{{ formatRelative(p.updated_at) }}</td>
                <td><div class="row gap-1">
                  <button type="button" class="btn btn-sm btn-ghost" @click="expanded = expanded === p.id ? null : p.id">{{ expanded === p.id ? 'Hide' : 'Details' }}</button>
                  <button v-if="auth.can('update:apply') && !isTerminal(p.status)" type="button" class="btn btn-sm btn-danger" @click="openAbort(p)">Abort</button>
                </div></td>
              </tr>
              <tr v-if="expanded === p.id">
                <td colspan="7">
                  <div class="small muted mb-1">Health gate {{ p.health_gate_seconds }}s <span v-if="p.abort_reason"> - abort reason: {{ p.abort_reason }}</span></div>
                  <div class="table-wrap"><table class="table">
                    <thead><tr><th>Server</th><th>Wave</th><th>Status</th><th>Observed version</th><th>Task</th><th>Error</th></tr></thead>
                    <tbody>
                      <tr v-for="t in p.targets" :key="t.server_id">
                        <td>{{ serverName(t.server_id) }}<div class="small muted mono">{{ t.server_id.slice(0, 8) }}</div></td>
                        <td>{{ t.wave }}</td>
                        <td><AppBadge :status="t.status" /></td>
                        <td class="small">{{ t.observed_version || '-' }}</td>
                        <td class="mono small">{{ t.task_id ? t.task_id.slice(0, 8) : '-' }}</td>
                        <td class="small">{{ t.error_code || t.result || '-' }}</td>
                      </tr>
                    </tbody>
                  </table></div>
                </td>
              </tr>
            </template>
            <tr v-if="plans.length === 0"><td colspan="7" class="table-empty">No update plans yet.</td></tr>
          </tbody>
        </table></div>
        <div class="card-body small muted">Uploaded bundles must be signed Agent-only linux/amd64 releases matching the pinned Hysteria Core. Each target executes a durable operation task via its enrolled Agent; the next wave waits for all current-wave targets to report success and heartbeat the target Agent version.</div>
      </div>
    </div>

    <AppModal :open="uploadOpen" title="Upload signed Agent bundle" size="md" @close="uploadOpen = false">
      <div v-if="uploadError" class="alert-banner danger mb-3">{{ uploadError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="up-pub">Release public key (64 hex characters)</label><input id="up-pub" v-model="uploadForm.public_key_hex" class="input mono" maxlength="64" placeholder="ed25519 public key hex" /></div>
        <div class="form-field"><label for="up-file">Signed bundle archive (.tar.gz, max 64 MiB)</label><input id="up-file" type="file" accept=".tar.gz,.tgz,application/gzip" class="input" @change="onFileChange" /><span class="form-help">The Control Plane verifies the Ed25519 signature, manifest, and pinned Core hash before storing the archive.</span></div>
        <div class="alert-banner warning">Upload requires recent step-up re-authentication.</div>
        <div class="form-field"><label for="up-pw">Current password (step-up)</label><input id="up-pw" v-model="uploadForm.stepup_password" type="password" class="input" autocomplete="current-password" /></div>
        <div v-if="auth.me?.totp_enabled" class="form-field"><label for="up-code">TOTP code</label><input id="up-code" v-model="uploadForm.stepup_code" class="input mono" inputmode="numeric" autocomplete="one-time-code" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="uploadOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="uploadBusy" @click="uploadBundle">{{ uploadBusy ? 'Verifying...' : 'Verify and upload' }}</button></template>
    </AppModal>

    <AppModal :open="planOpen" title="Create coordinated update plan" size="md" @close="planOpen = false">
      <div v-if="planError" class="alert-banner danger mb-3">{{ planError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="pl-art">Verified bundle</label><select id="pl-art" v-model="planForm.artifact_id" class="select"><option v-for="a in artifacts" :key="a.id" :value="a.id">{{ a.version }} ({{ a.id.slice(0, 8) }})</option></select></div>
        <div class="form-grid">
          <div class="form-field"><label for="pl-pct">Percentage wave percent</label><input id="pl-pct" v-model.number="planForm.canary_percent" type="number" min="1" max="100" class="input" /></div>
          <div class="form-field"><label for="pl-gate">Health gate (seconds)</label><input id="pl-gate" v-model.number="planForm.health_gate_seconds" type="number" min="10" max="3600" class="input" /></div>
        </div>
        <div class="form-field"><label>Target servers (empty = all active enrolled remote servers)</label>
          <div class="stack-sm">
            <label v-for="s in remoteServers" :key="s.server_id" class="checkbox-row small"><input v-model="planForm.server_ids" type="checkbox" :value="s.server_id" /> {{ s.name }} <span class="muted">({{ s.status }})</span></label>
            <span v-if="remoteServers.length === 0" class="small muted">No active remote servers enrolled.</span>
          </div>
        </div>
        <div class="alert-banner warning">Creating a plan queues the canary wave immediately. Requires step-up re-authentication.</div>
        <div class="form-field"><label for="pl-pw">Current password (step-up)</label><input id="pl-pw" v-model="planForm.stepup_password" type="password" class="input" autocomplete="current-password" /></div>
        <div v-if="auth.me?.totp_enabled" class="form-field"><label for="pl-code">TOTP code</label><input id="pl-code" v-model="planForm.stepup_code" class="input mono" inputmode="numeric" autocomplete="one-time-code" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="planOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="planBusy || !planForm.artifact_id" @click="createPlan">{{ planBusy ? 'Creating...' : 'Create plan' }}</button></template>
    </AppModal>

    <AppModal :open="abortOpen" title="Abort update plan" size="sm" @close="abortOpen = false">
      <div v-if="abortError" class="alert-banner danger mb-3">{{ abortError }}</div>
      <div class="stack-sm">
        <p>Abort plan <span class="mono">{{ abortTarget?.id.slice(0, 8) }}</span> for version {{ abortTarget?.version }}? Later waves are halted and queued/leased tasks are cancelled where safe.</p>
        <div class="form-field"><label for="ab-reason">Reason</label><input id="ab-reason" v-model="abortForm.reason" class="input" maxlength="128" /></div>
        <div class="form-field"><label for="ab-pw">Current password (step-up)</label><input id="ab-pw" v-model="abortForm.stepup_password" type="password" class="input" autocomplete="current-password" /></div>
        <div v-if="auth.me?.totp_enabled" class="form-field"><label for="ab-code">TOTP code</label><input id="ab-code" v-model="abortForm.stepup_code" class="input mono" inputmode="numeric" autocomplete="one-time-code" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="abortOpen = false">Cancel</button><button type="button" class="btn btn-danger" :disabled="abortBusy" @click="abortPlan">{{ abortBusy ? 'Aborting...' : 'Abort plan' }}</button></template>
    </AppModal>
  </div>
</template>
