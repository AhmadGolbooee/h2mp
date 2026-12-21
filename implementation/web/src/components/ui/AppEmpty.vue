<script setup lang="ts">
withDefaults(defineProps<{ title?: string; message?: string }>(), { title: 'Nothing here yet', message: 'Data will appear here once available.' })
</script>

<template>
  <div class="empty-state">
    <div class="empty-title">{{ title }}</div>
    <div>{{ message }}</div>
    <div v-if="$slots.default" class="mt-3"><slot /></div>
  </div>
</template>
