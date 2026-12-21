<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useUiStore } from '@/stores/ui'
import AppModal from './AppModal.vue'

const ui = useUiStore()
const typed = ref('')
const state = computed(() => ui.confirmState)

watch(() => ui.confirmState, () => { typed.value = '' })

const confirmDisabled = computed(() => {
  const s = ui.confirmState
  if (!s) return true
  if (s.requireText) return typed.value.trim() !== s.requireText
  return false
})

function cancel() { ui.resolveConfirm(false) }
function accept() {
  if (confirmDisabled.value) return
  ui.resolveConfirm(true)
}
</script>

<template>
  <AppModal v-if="state" :open="state.open" :title="state.title" size="sm" @close="cancel">
    <div class="stack-sm">
      <p>{{ state.message }}</p>
      <div v-if="state.resource" class="alert-banner">
        <strong>Target:</strong> <span class="mono">{{ state.resource }}</span>
      </div>
      <div v-if="state.impact" class="alert-banner warning">
        <strong>Impact:</strong> {{ state.impact }}
      </div>
      <div v-if="state.requireText" class="form-field">
        <label for="confirm-typed">Type <span class="mono">{{ state.requireText }}</span> to confirm</label>
        <input id="confirm-typed" v-model="typed" class="input" autocomplete="off" />
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn" @click="cancel">{{ state.cancelLabel || 'Cancel' }}</button>
      <button type="button" class="btn" :class="state.danger ? 'btn-danger' : 'btn-primary'" :disabled="confirmDisabled" @click="accept">
        {{ state.confirmLabel || 'Confirm' }}
      </button>
    </template>
  </AppModal>
</template>
