<script setup lang="ts">
withDefaults(defineProps<{ hasPrev?: boolean; hasNext?: boolean; info?: string; loading?: boolean }>(), { hasPrev: false, hasNext: false, info: '', loading: false })
const emit = defineEmits<{ (e: 'prev'): void; (e: 'next'): void }>()
</script>

<template>
  <div class="table-footer">
    <span class="pagination-info">{{ info }}</span>
    <div class="pagination">
      <button type="button" class="btn btn-sm" :disabled="!hasPrev || loading" @click="emit('prev')">Previous</button>
      <button type="button" class="btn btn-sm" :disabled="!hasNext || loading" @click="emit('next')">Next</button>
    </div>
  </div>
</template>
