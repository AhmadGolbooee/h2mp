<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import AppShell from '@/components/layout/AppShell.vue'
import AppConfirm from '@/components/ui/AppConfirm.vue'
import AppToasts from '@/components/ui/AppToasts.vue'

const route = useRoute()
const isPublic = computed(() => route.meta.public === true)
</script>

<template>
  <AppShell v-if="!isPublic" />
  <router-view v-else />
  <AppConfirm />
  <AppToasts />
</template>
