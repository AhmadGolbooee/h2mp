<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ACMEAccountView, ACMEIssueResult, CertificateAssignmentPreview, CertificateView, InstanceView, OperationAccepted } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDate } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const certs = ref<CertificateView[]>([])
const accounts = ref<ACMEAccountView[]>([])
const instances = ref<InstanceView[]>([])
const loading = ref(true)
const error = ref('')

const importOpen = ref(false)
const importForm = ref({ name: '', cert_pem: '', key_pem: '', auto_renew: false })
const generateOpen = ref(false)
const generateForm = ref({ name: '', sans: '' })
const accountOpen = ref(false)
const accountForm = ref({ name: '', directory_url: 'https://acme-staging-v02.api.letsencrypt.org/directory', contact_email: '' })
const issueOpen = ref(false)
const issueForm = ref({ name: '', account_id: '', domains: '', http01_listen: ':80', auto_renew: true })
const assignOpen = ref(false)
const assignTarget = ref<CertificateView | null>(null)
const assignInstance = ref('')
const assignPreview = ref<CertificateAssignmentPreview | null>(null)
const assignBusy = ref(false)
const formError = ref('')
const busy = ref(false)

const expiring = computed(() => certs.value.filter((c) => ['expiring', 'expired', 'invalid'].includes(c.verification_status)))
const accountName = (id?: string | null) => accounts.value.find((a) => a.id === id)?.name || (id ? id.slice(0, 8) : '—')

async function waitTask(task: OperationAccepted, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const op = await api.get<any>(`/operations/${task.operation_id}`)
    if (['succeeded', 'failed', 'cancelled', 'rolled_back', 'failed_rollback'].includes(op.status)) return op
    await new Promise((resolve) => setTimeout(resolve, 500))
  }
  return null
}

async function load() {
  loading.value = true; error.value = ''
  try {
    const [c, a, i] = await Promise.all([
      api.get<{ items: CertificateView[] }>('/certificates'),
      api.get<{ items: ACMEAccountView[] }>('/acme-accounts').catch(() => ({ items: [] })),
      api.get<{ items: InstanceView[] }>('/instances', { query: { limit: 200 } }).catch(() => ({ items: [] })),
    ])
    certs.value = c.items || []
    accounts.value = a.items || []
    instances.value = i.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}

function openImport() { importForm.value = { name: '', cert_pem: '', key_pem: '', auto_renew: false }; formError.value = ''; importOpen.value = true }
async function submitImport() {
  formError.value = ''; busy.value = true
  try {
    await api.post('/certificates/import', importForm.value)
    importOpen.value = false; ui.success('Certificate imported', 'Private key encrypted at rest and never returned.'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
function openGenerate() { generateForm.value = { name: '', sans: '' }; formError.value = ''; generateOpen.value = true }
async function submitGenerate() {
  formError.value = ''; busy.value = true
  try {
    const sans = generateForm.value.sans.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean)
    await api.post('/certificates/generate', { name: generateForm.value.name, sans, auto_renew: false })
    generateOpen.value = false; ui.success('Self-signed certificate generated'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
function openAccount() { accountForm.value = { name: '', directory_url: 'https://acme-staging-v02.api.letsencrypt.org/directory', contact_email: '' }; formError.value = ''; accountOpen.value = true }
async function submitAccount() {
  formError.value = ''; busy.value = true
  try {
    await api.post('/acme-accounts', accountForm.value)
    accountOpen.value = false; ui.success('ACME account created', 'Account key is encrypted and never returned.'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
function openIssue() {
  issueForm.value = { name: '', account_id: accounts.value[0]?.id || '', domains: '', http01_listen: ':80', auto_renew: true }
  formError.value = ''; issueOpen.value = true
}
async function submitIssue() {
  formError.value = ''; busy.value = true
  try {
    const domains = issueForm.value.domains.split(/[\s,]+/).map((d) => d.trim()).filter(Boolean)
    const result = await api.post<ACMEIssueResult>('/certificates/acme/issue', { ...issueForm.value, domains })
    issueOpen.value = false; ui.success('ACME certificate issued', `${result.certificate.name} valid until ${formatDate(result.certificate.not_after)}`); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
async function verify(cert: CertificateView) {
  try {
    const view = await api.post<CertificateView>(`/certificates/${cert.id}/verify`)
    ui.success('Certificate verified', `${view.verification_status} · key ${view.key_match ? 'match' : 'mismatch'}`)
    await load()
  } catch (err) { ui.error('Verification failed', errorMessage(err)) }
}
async function renew(cert: CertificateView) {
  const ok = await ui.confirm({
    title: 'Renew ACME certificate', message: `Renew ${cert.name}?`, resource: cert.name,
    impact: cert.instance_id ? 'The renewed certificate is validated and applied to its assigned instance via certificate-only hot reload.' : 'The certificate inventory entry is updated in place.',
    confirmLabel: 'Renew',
  })
  if (!ok) return
  busy.value = true
  try {
    const result = await api.post<ACMEIssueResult>(`/certificates/${cert.id}/renew`, { apply: !!cert.instance_id, confirm: !!cert.instance_id })
    if (result.operation) {
      const op = await waitTask(result.operation)
      if (op?.status === 'succeeded') ui.success('Certificate renewed and reloaded')
      else ui.warning('Renewed but apply is pending/failed', op?.error_message || 'Check operations history')
    } else ui.success('Certificate renewed')
    await load()
  } catch (err) { ui.error('Renewal failed', errorMessage(err)) } finally { busy.value = false }
}
async function remove(cert: CertificateView) {
  const ok = await ui.confirm({ title: 'Delete certificate', message: `Delete ${cert.name}?`, resource: cert.name, impact: 'Unassigned inventory only; deployed certificates must be replaced first.', danger: true, confirmLabel: 'Delete' })
  if (!ok) return
  try { await api.delete(`/certificates/${cert.id}`); ui.success('Certificate deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function openAssign(cert: CertificateView) { assignTarget.value = cert; assignInstance.value = cert.instance_id || ''; assignPreview.value = null; formError.value = ''; assignOpen.value = true }
async function previewAssign() {
  if (!assignTarget.value || !assignInstance.value) return
  formError.value = ''; assignBusy.value = true
  try { assignPreview.value = await api.post<CertificateAssignmentPreview>(`/certificates/${assignTarget.value.id}/assignment/preview`, { instance_id: assignInstance.value }) }
  catch (err) { formError.value = errorMessage(err) } finally { assignBusy.value = false }
}
async function confirmAssign() {
  if (!assignTarget.value || !assignInstance.value || !assignPreview.value?.compatible) return
  formError.value = ''; assignBusy.value = true
  try {
    const task = await api.post<OperationAccepted>(`/certificates/${assignTarget.value.id}/assign`, { instance_id: assignInstance.value, confirm: true })
    assignOpen.value = false
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Certificate assigned and reloaded', 'Certificate-only change uses Core hot reload.')
    else ui.warning('Assignment operation pending/failed', op?.error_message || 'Check operations history')
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { assignBusy.value = false }
}
async function unassign(cert: CertificateView) {
  const ok = await ui.confirm({ title: 'Remove certificate association', message: `Remove association for ${cert.name}?`, resource: cert.name, impact: 'Only safe when the certificate is not deployed to the active instance configuration.', confirmLabel: 'Remove association' })
  if (!ok) return
  try { await api.delete(`/certificates/${cert.id}/assignment`); ui.success('Association removed'); await load() } catch (err) { ui.error('Remove failed', errorMessage(err)) }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Certificates</h1><div class="page-subtitle">Verified certificate inventory, import, self-signed generation, ACME HTTP-01 issuance/renewal, and certificate-only instance assignment.</div></div>
      <div class="row">
        <button v-if="auth.can('certificate:write')" type="button" class="btn" @click="openAccount">ACME account</button>
        <button v-if="auth.can('certificate:write')" type="button" class="btn" @click="openIssue">ACME issue</button>
        <button v-if="auth.can('certificate:write')" type="button" class="btn" @click="openImport">Import</button>
        <button v-if="auth.can('certificate:write')" type="button" class="btn btn-primary" @click="openGenerate">Generate</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div v-if="expiring.length" class="alert-banner warning mb-3"><strong>Certificate attention:</strong> {{ expiring.length }} certificate(s) expired, invalid, or expiring soon.</div>
    <div class="card mb-4"><div class="card-body small muted">Inventory status is computed by parsing the actual certificate and decrypting/matching the private key — database metadata alone is never trusted. Private keys are never returned, logged, or audited. ACME support in M10 is HTTP-01 only; DNS-01 provider automation is deferred/blocked pending G-B16/OQ-19.</div></div>
    <AppSkeleton v-if="loading && certs.length === 0" :rows="5" />
    <div v-else class="card">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Name</th><th>Type</th><th>Status</th><th>Subject / SANs</th><th>Issuer</th><th>Expires</th><th>Key</th><th>Instance</th><th>Actions</th></tr></thead>
        <tbody>
          <tr v-for="c in certs" :key="c.id">
            <td><div class="strong">{{ c.name }}</div><div class="small muted mono">{{ c.fingerprint_sha256.slice(0, 16) }}…</div></td>
            <td><span class="tag">{{ c.origin || c.kind }}</span><div v-if="c.origin === 'acme'" class="small muted">{{ c.challenge }} · {{ accountName(c.acme_account_ref) }}</div></td>
            <td><AppBadge :tone="c.verification_status === 'valid' ? 'success' : c.verification_status === 'expiring' ? 'warning' : 'danger'" :label="c.verification_status" /><div class="small muted">renewal: {{ c.renewal_status }}</div></td>
            <td><div class="small">{{ c.subject }}</div><div class="small muted">{{ (c.sans || []).join(', ') }}</div></td>
            <td class="small">{{ c.issuer }}</td>
            <td class="small">{{ formatDate(c.not_after) }}<div class="small muted">{{ c.remaining_days }} day(s)</div></td>
            <td class="small">{{ c.key_algorithm || '—' }}<div v-if="c.verification_error" class="small text-danger">{{ c.verification_error }}</div></td>
            <td class="small">{{ c.assigned_instance_name || '—' }}<div v-if="c.deployed_generation" class="small muted">gen {{ c.deployed_generation }}</div></td>
            <td><div class="row gap-1">
              <button type="button" class="btn btn-sm" @click="verify(c)">Verify</button>
              <button v-if="auth.can('certificate:write')" type="button" class="btn btn-sm" @click="openAssign(c)">Assign</button>
              <button v-if="auth.can('certificate:write') && c.origin === 'acme'" type="button" class="btn btn-sm" :disabled="busy" @click="renew(c)">Renew</button>
              <button v-if="auth.can('certificate:write') && c.instance_id" type="button" class="btn btn-sm" @click="unassign(c)">Unassign</button>
              <button v-if="auth.can('certificate:write') && !c.instance_id" type="button" class="btn btn-sm btn-danger" @click="remove(c)">Delete</button>
            </div></td>
          </tr>
          <tr v-if="certs.length === 0"><td colspan="9" class="table-empty">No certificates yet. Generate or import one, or create an ACME account and issue via HTTP-01.</td></tr>
        </tbody>
      </table></div>
    </div>

    <AppModal :open="importOpen" title="Import certificate" size="lg" @close="importOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="cert-import-name">Name</label><input id="cert-import-name" v-model="importForm.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="cert-import-cert">Certificate chain PEM</label><textarea id="cert-import-cert" v-model="importForm.cert_pem" class="textarea mono" rows="6" placeholder="-----BEGIN CERTIFICATE-----" /></div>
        <div class="form-field"><label for="cert-import-key">Private key PEM (write-only)</label><textarea id="cert-import-key" v-model="importForm.key_pem" class="textarea mono" rows="5" autocomplete="off" placeholder="-----BEGIN PRIVATE KEY-----" /><span class="form-help">Encrypted at rest; never returned, logged, or exported. Key must match the certificate and use an approved algorithm (ECDSA P-256+, RSA ≥2048, Ed25519).</span></div>
      </div>
      <template #footer><button type="button" class="btn" @click="importOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="submitImport">Import certificate</button></template>
    </AppModal>

    <AppModal :open="generateOpen" title="Generate self-signed certificate" size="md" @close="generateOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="cert-gen-name">Name</label><input id="cert-gen-name" v-model="generateForm.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="cert-gen-sans">SANs (comma/space separated)</label><input id="cert-gen-sans" v-model="generateForm.sans" class="input" placeholder="vpn.example.com, 127.0.0.1" /><span class="form-help">ECDSA P-256, bounded 90-day validity, private key 0600 via Helper.</span></div>
      </div>
      <template #footer><button type="button" class="btn" @click="generateOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="submitGenerate">Generate</button></template>
    </AppModal>

    <AppModal :open="accountOpen" title="Create ACME account" size="md" @close="accountOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="acme-name">Account name</label><input id="acme-name" v-model="accountForm.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="acme-dir">Directory URL (HTTPS; staging default)</label><input id="acme-dir" v-model="accountForm.directory_url" class="input mono" /><span class="form-help">Production issuance is never used in tests. Plain HTTP is rejected except loopback test mode.</span></div>
        <div class="form-field"><label for="acme-email">Contact email</label><input id="acme-email" v-model="accountForm.contact_email" class="input" type="email" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="accountOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="submitAccount">Create account</button></template>
    </AppModal>

    <AppModal :open="issueOpen" title="Issue ACME certificate (HTTP-01)" size="md" @close="issueOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div v-if="accounts.length === 0" class="alert-banner warning">Create an ACME account first.</div>
        <div class="form-field"><label for="issue-name">Certificate name</label><input id="issue-name" v-model="issueForm.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="issue-account">ACME account</label><select id="issue-account" v-model="issueForm.account_id" class="select"><option value="">Select account…</option><option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.name }} · {{ a.contact_email }}</option></select></div>
        <div class="form-field"><label for="issue-domains">Domains (comma/space separated)</label><input id="issue-domains" v-model="issueForm.domains" class="input" placeholder="vpn.example.com, www.example.com" /><span class="form-help">Wildcard domains are not supported by HTTP-01. For Cloudflare DNS-01 automation (including wildcard/panel certificates), use the guided installer/wizard or the DNS-01 provider API. Compatible trusted certificates are selected automatically when an instance config is saved/applied.</span></div>
        <div class="form-field"><label for="issue-listen">HTTP-01 challenge listener</label><input id="issue-listen" v-model="issueForm.http01_listen" class="input mono" placeholder=":80" /><span class="form-help">Non-root CP needs port 80 reachable/forwarded to this listener (or CAP_NET_BIND_SERVICE); failure preserves existing inventory.</span></div>
        <label class="checkbox-row"><input v-model="issueForm.auto_renew" type="checkbox" /> Enable automatic renewal window</label>
      </div>
      <template #footer><button type="button" class="btn" @click="issueOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy || accounts.length === 0" @click="submitIssue">{{ busy ? 'Issuing…' : 'Issue via HTTP-01' }}</button></template>
    </AppModal>

    <AppModal :open="assignOpen" title="Assign certificate" size="md" @close="assignOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div v-if="assignTarget" class="stack-sm">
        <p class="small muted">Certificate: <span class="strong">{{ assignTarget.name }}</span> · {{ assignTarget.fingerprint_sha256.slice(0, 16) }}…</p>
        <div class="form-field"><label for="assign-instance">Instance</label><select id="assign-instance" v-model="assignInstance" class="select" @change="assignPreview = null"><option value="">Select instance…</option><option v-for="i in instances" :key="i.instance.id" :value="i.instance.id">{{ i.instance.name }} ({{ i.instance.status }})</option></select></div>
        <button type="button" class="btn" :disabled="!assignInstance || assignBusy" @click="previewAssign">Preview assignment</button>
        <div v-if="assignPreview" class="card"><div class="card-body">
          <dl class="kv-list">
            <dt>Compatible</dt><dd><AppBadge :tone="assignPreview.compatible ? 'success' : 'danger'" :label="assignPreview.compatible ? 'Compatible' : 'Blocked'" /></dd>
            <dt>Instance</dt><dd>{{ assignPreview.instance_name }} · generation {{ assignPreview.current_generation }}</dd>
            <dt>Changes certificate</dt><dd>{{ assignPreview.changes_certificate ? 'Yes' : 'No' }}</dd>
            <dt>Requires restart</dt><dd>{{ assignPreview.requires_restart ? 'Yes' : 'No — certificate-only hot reload' }}</dd>
            <dt>Impact</dt><dd class="small">{{ assignPreview.impact }}</dd>
          </dl>
          <div v-if="assignPreview.errors.length" class="alert-banner danger mt-2">{{ assignPreview.errors.join('; ') }}</div>
        </div></div>
      </div>
      <template #footer><button type="button" class="btn" @click="assignOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="!assignPreview?.compatible || assignBusy" @click="confirmAssign">{{ assignBusy ? 'Working…' : 'Confirm assignment' }}</button></template>
    </AppModal>
  </div>
</template>