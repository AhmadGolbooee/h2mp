<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { InstanceList, OperationTask, OperationTemplate } from '@/api/types'
import AppTable from '@/components/ui/AppTable.vue'
import type { TableColumn } from '@/components/ui/AppTable.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppPagination from '@/components/ui/AppPagination.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSavedViews from '@/components/ui/AppSavedViews.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative, titleCase } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const tab = ref<'timeline' | 'templates' | 'bulk'>('timeline')
const tasks = ref<OperationTask[]>([])
const loading = ref(true)
const error = ref('')
const nextCursor = ref('')
const cursorStack = ref<string[]>([])
const filters = ref({ status: '', type: '', target_id: '' })
const limit = ref(50)
const columns: TableColumn[] = [
  { key: 'type', label: 'Type' },
  { key: 'target_id', label: 'Target' },
  { key: 'status', label: 'Status' },
  { key: 'attempt', label: 'Attempt', align: 'right' },
  { key: 'created_at', label: 'Created' },
  { key: 'completed_at', label: 'Completed' },
  { key: 'error', label: 'Error' },
  { key: 'actions', label: 'Actions', align: 'right' },
]
const templates = ref<OperationTemplate[]>([])
const templateOpen = ref(false)
const editingTemplate = ref<OperationTemplate | null>(null)
const templateForm = ref<any>({ name: '', description: '', operation_type: 'instance.restart', parameters: '{}', requires_confirmation: true })
const templateError = ref('')

const instances = ref<Array<{ id: string; name: string }>>([])
const bulkForm = ref({ action: 'restart', instance_ids: [] as string[] })
const bulkPreview = ref<any>(null)
const bulkBusy = ref(false)

async function load(cursor = '') {
  loading.value = true; error.value = ''
  try {
    const resp = await api.get<{ items: OperationTask[]; next_cursor?: string }>('/operations', { query: { limit: limit.value, cursor, ...filters.value } })
    tasks.value = resp.items || []; nextCursor.value = resp.next_cursor || ''
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadTemplates() {
  try { templates.value = (await api.get<{ items: OperationTemplate[] }>('/operation-templates')).items || [] } catch { templates.value = [] }
}
async function loadInstances() {
  try { instances.value = ((await api.get<InstanceList>('/instances', { query: { limit: 200 } })).items || []).map((i) => ({ id: i.instance.id, name: i.instance.name })) } catch { instances.value = [] }
}
function applyFilters() { cursorStack.value = []; load() }
function resetFilters() { filters.value = { status: '', type: '', target_id: '' }; applyFilters() }
function nextPage() { if (!nextCursor.value) return; cursorStack.value.push(nextCursor.value); load(nextCursor.value) }
function prevPage() { cursorStack.value.pop(); load(cursorStack.value[cursorStack.value.length - 1] || '') }
function applySavedView(view: { filters: Record<string, any>; sort: string; page_size: number }) {
  filters.value = { status: view.filters.status || '', type: view.filters.type || '', target_id: view.filters.target_id || '' }
  if (view.page_size) limit.value = view.page_size
  applyFilters()
}
async function cancelTask(task: OperationTask) {
  const ok = await ui.confirm({ title: 'Cancel operation', message: `Cancel ${task.type} (${task.id.slice(0, 8)})?`, resource: task.id, impact: 'Only non-running tasks may be cancelled. Running work must finish or be handled by the Agent.', danger: true, confirmLabel: 'Cancel operation' })
  if (!ok) return
  try { await api.post(`/operations/${task.id}/cancel`); ui.success('Operation cancelled'); await load() } catch (err) { ui.error('Cancel failed', errorMessage(err)) }
}
async function retryTask(task: OperationTask) {
  const ok = await ui.confirm({ title: 'Retry operation', message: `Retry terminal ${task.type} (${task.id.slice(0, 8)})?`, resource: task.id, impact: 'A new operation task is created with the same typed parameters and audited.', confirmLabel: 'Retry operation' })
  if (!ok) return
  try { await api.post(`/operations/${task.id}/retry`, {}, { headers: { 'Idempotency-Key': crypto.randomUUID() } }); ui.success('Retry enqueued'); await load() } catch (err) { ui.error('Retry failed', errorMessage(err)) }
}
function openTemplate(template?: OperationTemplate) {
  editingTemplate.value = template || null; templateError.value = ''
  templateForm.value = template ? { name: template.name, description: template.description, operation_type: template.operation_type, parameters: JSON.stringify(template.parameters || {}, null, 2), requires_confirmation: template.requires_confirmation } : { name: '', description: '', operation_type: 'instance.restart', parameters: '{}', requires_confirmation: true }
  templateOpen.value = true
}
async function saveTemplate() {
  templateError.value = ''
  let params: any
  try { params = JSON.parse(templateForm.value.parameters || '{}') } catch { templateError.value = 'Parameters must be valid JSON'; return }
  try {
    const body = { ...templateForm.value, parameters: params }
    if (editingTemplate.value) await api.patch(`/operation-templates/${editingTemplate.value.id}`, body, { headers: { 'If-Match': `"${editingTemplate.value.version}"` } })
    else await api.post('/operation-templates', body)
    templateOpen.value = false; ui.success(editingTemplate.value ? 'Template updated' : 'Template created'); await loadTemplates()
  } catch (err) { templateError.value = errorMessage(err) }
}
async function deleteTemplate(template: OperationTemplate) {
  const ok = await ui.confirm({ title: 'Delete operation template', message: `Delete “${template.name}”?`, resource: template.name, impact: 'Templates are reusable definitions only; existing operation tasks are unchanged.', danger: true, confirmLabel: 'Delete template' })
  if (!ok) return
  try { await api.delete(`/operation-templates/${template.id}`); ui.success('Template deleted'); await loadTemplates() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function toggleBulk(id: string) { bulkForm.value.instance_ids = bulkForm.value.instance_ids.includes(id) ? bulkForm.value.instance_ids.filter((x) => x !== id) : [...bulkForm.value.instance_ids, id] }
async function previewBulk() {
  bulkBusy.value = true
  try { bulkPreview.value = await api.post<any>('/operations/bulk/preview', { action: bulkForm.value.action, instance_ids: bulkForm.value.instance_ids }) } catch (err) { ui.error('Preview failed', errorMessage(err)) } finally { bulkBusy.value = false }
}
async function executeBulk() {
  const ok = await ui.confirm({ title: 'Execute bulk instance operation', message: `Apply “${bulkForm.value.action}” to ${bulkForm.value.instance_ids.length} instance(s)?`, resource: `${bulkForm.value.instance_ids.length} instances`, impact: 'Each operation is enqueued through the existing durable operations engine and audited; partial failures are reported per item.', danger: ['stop', 'restart'].includes(bulkForm.value.action), confirmLabel: 'Execute' })
  if (!ok) return
  bulkBusy.value = true
  try { bulkPreview.value = await api.post<any>('/operations/bulk/execute', { action: bulkForm.value.action, instance_ids: bulkForm.value.instance_ids }); ui.success('Bulk operation enqueued'); await load() } catch (err) { ui.error('Bulk operation failed', errorMessage(err)) } finally { bulkBusy.value = false }
}

onMounted(async () => { await load(); await loadTemplates(); await loadInstances() })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Operations</h1><div class="page-subtitle">Durable DB-backed operation timeline, reusable typed templates and safe bounded bulk actions. No second task queue.</div></div>
      <div class="row"><router-link to="/jobs" class="btn">Scheduled jobs</router-link></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="tabs">
      <button type="button" class="tab" :class="{ active: tab === 'timeline' }" @click="tab = 'timeline'">Timeline</button>
      <button type="button" class="tab" :class="{ active: tab === 'templates' }" @click="tab = 'templates'">Templates</button>
      <button type="button" class="tab" :class="{ active: tab === 'bulk' }" @click="tab = 'bulk'">Bulk instances</button>
    </div>

    <div v-if="tab === 'timeline'" class="card">
      <div class="table-toolbar">
        <select v-model="filters.status" class="select select-sm" aria-label="Status filter" @change="applyFilters"><option value="">All statuses</option><option v-for="s in ['queued','leased','dispatched','running','succeeded','failed','cancelled','rolled_back','failed_rollback']" :key="s" :value="s">{{ titleCase(s) }}</option></select>
        <input v-model="filters.type" class="input input-sm" placeholder="Type filter" aria-label="Type filter" />
        <input v-model="filters.target_id" class="input input-sm" placeholder="Target ID" aria-label="Target ID filter" />
        <button type="button" class="btn btn-sm" @click="resetFilters">Reset</button>
        <span class="spacer" />
        <AppSavedViews resource="operations" :filters="filters" :columns="columns.map((c) => c.key)" sort="created_at_desc" :page-size="limit" @apply="applySavedView" />
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(cursorStack[cursorStack.length - 1] || '')">Refresh</button>
      </div>
      <AppTable :columns="columns" :rows="tasks" :loading="loading" empty-text="No operations yet">
        <template #cell-type="{ row }"><span class="mono small">{{ row.type }}</span></template>
        <template #cell-target_id="{ row }"><span class="mono small">{{ row.target_id.slice(0, 8) }}</span></template>
        <template #cell-status="{ row }"><AppBadge :status="row.status" /></template>
        <template #cell-attempt="{ row }">{{ row.attempt }}/{{ row.max_attempts }}</template>
        <template #cell-created_at="{ row }"><span class="small">{{ formatDateTime(row.created_at) }}</span></template>
        <template #cell-completed_at="{ row }"><span class="small">{{ row.completed_at ? formatRelative(row.completed_at) : '—' }}</span></template>
        <template #cell-error="{ row }"><span class="small text-danger">{{ row.error_message || row.error_code || '—' }}</span></template>
        <template #cell-actions="{ row }">
          <div class="row gap-1">
            <router-link v-if="row.target_id" class="btn btn-sm" :to="row.target_type === 'instance' ? `/instances/${row.target_id}` : `/users/${row.target_id}`">Target</router-link>
            <button v-if="auth.can('operations:write') && !['succeeded','failed','cancelled','rolled_back','failed_rollback'].includes(row.status)" type="button" class="btn btn-sm btn-danger" @click="cancelTask(row)">Cancel</button>
            <button v-if="auth.can('operations:write') && ['failed','cancelled','rolled_back','failed_rollback'].includes(row.status)" type="button" class="btn btn-sm" @click="retryTask(row)">Retry</button>
          </div>
        </template>
      </AppTable>
      <AppPagination :has-prev="cursorStack.length > 0" :has-next="!!nextCursor" :info="`${tasks.length} operation(s)`" :loading="loading" @prev="prevPage" @next="nextPage" />
    </div>

    <div v-else-if="tab === 'templates'" class="stack">
      <div class="row-between"><h2>Operation templates</h2><button v-if="auth.can('operations:write')" type="button" class="btn btn-primary" @click="openTemplate()">New template</button></div>
      <div class="card"><div class="table-wrap"><table class="table"><thead><tr><th>Name</th><th>Type</th><th>Parameters</th><th>Confirmation</th><th>Actions</th></tr></thead><tbody>
        <tr v-for="t in templates" :key="t.id"><td class="strong">{{ t.name }}</td><td class="mono small">{{ t.operation_type }}</td><td class="mono small">{{ JSON.stringify(t.parameters) }}</td><td>{{ t.requires_confirmation ? 'Required' : 'Optional' }}</td><td><div class="row gap-1"><button v-if="auth.can('operations:write')" type="button" class="btn btn-sm" @click="openTemplate(t)">Edit</button><button v-if="auth.can('operations:write')" type="button" class="btn btn-sm btn-danger" @click="deleteTemplate(t)">Delete</button></div></td></tr>
        <tr v-if="templates.length === 0"><td colspan="5" class="table-empty">No operation templates</td></tr>
      </tbody></table></div></div>
    </div>

    <div v-else class="card"><div class="card-body stack">
      <div class="form-grid">
        <div class="form-field"><label for="bulk-op">Action</label><select id="bulk-op" v-model="bulkForm.action" class="select"><option value="start">Start</option><option value="stop">Stop</option><option value="restart">Restart</option></select></div>
      </div>
      <div class="form-field"><label>Instances</label><div class="instance-pick-list"><label v-for="i in instances" :key="i.id" class="checkbox-row"><input type="checkbox" :checked="bulkForm.instance_ids.includes(i.id)" @change="toggleBulk(i.id)" />{{ i.name }} <span class="mono small muted">{{ i.id.slice(0, 8) }}</span></label><div v-if="instances.length === 0" class="empty-state">No instances</div></div></div>
      <div class="row"><button type="button" class="btn" :disabled="bulkBusy" @click="previewBulk">Preview</button><button type="button" class="btn btn-primary" :disabled="bulkBusy || !bulkPreview" @click="executeBulk">Execute</button></div>
      <div v-if="bulkPreview" class="table-wrap"><table class="table"><thead><tr><th>ID</th><th>Status</th><th>Result</th><th>Operation</th></tr></thead><tbody>
        <tr v-for="item in bulkPreview.items" :key="item.id"><td class="mono small">{{ item.id }}</td><td>{{ item.status || '—' }}</td><td><AppBadge v-if="item.ok" status="success" /><span v-else class="small text-danger">{{ item.error }}</span></td><td class="mono small">{{ item.operation_id || '—' }}</td></tr>
      </tbody></table></div>
    </div></div>

    <AppModal :open="templateOpen" :title="editingTemplate ? 'Edit operation template' : 'Create operation template'" size="md" @close="templateOpen = false">
      <div v-if="templateError" class="alert-banner danger mb-3">{{ templateError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="ot-name">Name</label><input id="ot-name" v-model="templateForm.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="ot-type">Operation type</label><select id="ot-type" v-model="templateForm.operation_type" class="select"><option v-for="t in ['instance.start','instance.stop','instance.restart','instance.status','user.enable','user.disable','user.kick','user.reset_usage','subscription.rotate','subscription.revoke','backup.create','backup.verify','backup.delete']" :key="t" :value="t">{{ t }}</option></select></div>
        <div class="form-field full"><label for="ot-desc">Description</label><textarea id="ot-desc" v-model="templateForm.description" class="textarea" maxlength="500" /></div>
        <div class="form-field full"><label for="ot-params">Parameters JSON</label><textarea id="ot-params" v-model="templateForm.parameters" class="textarea mono" rows="5" /></div>
        <div class="form-field"><label class="checkbox-row"><input v-model="templateForm.requires_confirmation" type="checkbox" /> Require confirmation</label></div>
      </div>
      <template #footer><button type="button" class="btn" @click="templateOpen = false">Cancel</button><button type="button" class="btn btn-primary" @click="saveTemplate">Save template</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.instance-pick-list { max-height: 260px; overflow-y: auto; border: 1px solid var(--color-border); border-radius: 8px; padding: 8px; }
</style>