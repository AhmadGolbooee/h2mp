<script setup lang="ts">
withDefaults(defineProps<{ rows?: number }>(), { rows: 3 })
</script>

<template>
  <div class="stack-sm" aria-hidden="true">
    <div v-for="n in rows" :key="n" class="skeleton" :class="{ 'skeleton-lg': n === 1 }" />
  </div>
</template>

<style scoped>
.skeleton-lg { height: 28px; }
</style>
