<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { SavedView } from '@/api/types'
import AppModal from './AppModal.vue'
import { useUiStore } from '@/stores/ui'

const props = withDefaults(defineProps<{
  resource: string
  filters?: Record<string, any>
  columns?: string[]
  sort?: string
  pageSize?: number
}>(), { filters: () => ({}), columns: () => [], sort: '', pageSize: 50 })

const emit = defineEmits<{ (e: 'apply', view: { filters: Record<string, any>; columns: string[]; sort: string; page_size: number }): void }>()
const ui = useUiStore()
const views = ref<SavedView[]>([])
const selectedId = ref('')
const modalOpen = ref(false)
const saveName = ref('')
const saveNameError = ref('')
const saveDefault = ref(false)
const busy = ref(false)

async function load() {
  try {
    const resp = await api.get<{ items: SavedView[] }>('/saved-views', { query: { resource: props.resource } })
    views.value = resp.items || []
  } catch {
    views.value = []
  }
}
function applySelected() {
  const view = views.value.find((v) => v.id === selectedId.value)
  if (!view) return
  emit('apply', { filters: view.filters || {}, columns: view.columns || [], sort: view.sort || '', page_size: view.page_size || 50 })
}
async function saveView() {
  saveNameError.value = ''
  if (!saveName.value.trim()) { saveNameError.value = 'Name is required'; return }
  busy.value = true
  try {
    const created = await api.post<SavedView>('/saved-views', {
      resource: props.resource, name: saveName.value.trim(), filters: props.filters, sort: props.sort,
      columns: props.columns, page_size: props.pageSize || 50, is_default: saveDefault.value,
    })
    views.value.push(created)
    views.value.sort((a, b) => a.name.localeCompare(b.name))
    selectedId.value = created.id
    modalOpen.value = false
    saveName.value = ''
    saveDefault.value = false
    ui.success('Saved view created')
  } catch (err) {
    saveNameError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
async function deleteSelected() {
  const view = views.value.find((v) => v.id === selectedId.value)
  if (!view) return
  const ok = await ui.confirm({ title: 'Delete saved view', message: `Delete saved view “${view.name}”?`, confirmLabel: 'Delete', danger: true, resource: view.name })
  if (!ok) return
  try {
    await api.delete(`/saved-views/${view.id}`)
    views.value = views.value.filter((v) => v.id !== view.id)
    selectedId.value = ''
    ui.success('Saved view deleted')
  } catch (err) {
    ui.error('Unable to delete saved view', errorMessage(err))
  }
}
onMounted(load)
</script>

<template>
  <div class="row gap-2">
    <label class="sr-only" for="saved-view-select">Saved views</label>
    <select id="saved-view-select" v-model="selectedId" class="select select-sm" aria-label="Saved views">
      <option value="">Saved views…</option>
      <option v-for="v in views" :key="v.id" :value="v.id">{{ v.name }}{{ v.is_default ? ' (default)' : '' }}</option>
    </select>
    <button type="button" class="btn btn-sm" :disabled="!selectedId" @click="applySelected">Apply</button>
    <button type="button" class="btn btn-sm" @click="modalOpen = true">Save view</button>
    <button v-if="selectedId" type="button" class="btn btn-sm btn-danger" @click="deleteSelected">Delete view</button>
    <AppModal :open="modalOpen" title="Save current view" size="sm" @close="modalOpen = false">
      <div class="stack-sm">
        <div class="form-field">
          <label for="saved-view-name">View name</label>
          <input id="saved-view-name" v-model="saveName" class="input" maxlength="100" />
        </div>
        <label class="checkbox-row"><input v-model="saveDefault" type="checkbox" /> Set as default for this resource</label>
        <div v-if="saveNameError" class="form-error">{{ saveNameError }}</div>
      </div>
      <template #footer>
        <button type="button" class="btn" @click="modalOpen = false">Cancel</button>
        <button type="button" class="btn btn-primary" :disabled="busy" @click="saveView">Save view</button>
      </template>
    </AppModal>
  </div>
</template>
