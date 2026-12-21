<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'

const props = withDefaults(defineProps<{ open: boolean; title: string; size?: 'sm' | 'md' | 'lg' | 'xl' }>(), { size: 'md' })
const emit = defineEmits<{ (e: 'close'): void }>()
const dialog = ref<HTMLElement | null>(null)
let previousActive: HTMLElement | null = null

function focusables(): HTMLElement[] {
  if (!dialog.value) return []
  return Array.from(dialog.value.querySelectorAll<HTMLElement>(
    'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])',
  )).filter((el) => !el.hasAttribute('hidden'))
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.stopPropagation()
    emit('close')
    return
  }
  if (event.key !== 'Tab') return
  const items = focusables()
  if (items.length === 0) { event.preventDefault(); return }
  const first = items[0]
  const last = items[items.length - 1]
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
}

function activate() {
  previousActive = document.activeElement as HTMLElement | null
  nextTick(() => {
    const items = focusables()
    if (items.length > 0) items[0].focus()
    else dialog.value?.focus()
  })
  document.addEventListener('keydown', onKeydown)
}

function deactivate() {
  document.removeEventListener('keydown', onKeydown)
  if (previousActive && document.contains(previousActive)) previousActive.focus()
}

watch(() => props.open, (open) => { if (open) activate(); else deactivate() })
onBeforeUnmount(deactivate)
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="$emit('close')">
      <div ref="dialog" class="modal" :class="{ 'modal-lg': size === 'lg', 'modal-xl': size === 'xl' }" role="dialog" aria-modal="true" :aria-label="title" tabindex="-1">
        <div class="modal-header">
          <h2>{{ title }}</h2>
          <button type="button" class="icon-button" aria-label="Close dialog" @click="$emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 6L6 18M6 6l12 12" /></svg>
          </button>
        </div>
        <div class="modal-body">
          <slot />
        </div>
        <div v-if="$slots.footer" class="modal-footer">
          <slot name="footer" />
        </div>
      </div>
    </div>
  </Teleport>
</template>
