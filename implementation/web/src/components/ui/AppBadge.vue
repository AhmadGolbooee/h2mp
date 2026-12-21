<script setup lang="ts">
import { computed } from 'vue'
import { statusTone, titleCase } from '@/utils/format'

const props = defineProps<{ status?: string | null; tone?: string; label?: string }>()
const computedTone = computed(() => props.tone || statusTone(props.status))
</script>

<template>
  <span class="badge" :class="`badge-${computedTone}`"><span class="status-dot" />{{ label || titleCase(status) }}</span>
</template>
