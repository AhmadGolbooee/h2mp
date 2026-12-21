<script setup lang="ts">
withDefaults(defineProps<{ name: string; size?: number }>(), { size: 18 })
</script>

<template>
  <svg :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <template v-if="name === 'dashboard'"><rect x="3" y="3" width="7" height="7" rx="1.5" /><rect x="14" y="3" width="7" height="7" rx="1.5" /><rect x="3" y="14" width="7" height="7" rx="1.5" /><rect x="14" y="14" width="7" height="7" rx="1.5" /></template>
    <template v-else-if="name === 'users'"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" /><circle cx="9" cy="7" r="4" /><path d="M22 21v-2a4 4 0 0 0-3-3.87" /><path d="M16 3.13a4 4 0 0 1 0 7.75" /></template>
    <template v-else-if="name === 'groups'"><circle cx="12" cy="8" r="3" /><path d="M5 21v-1a7 7 0 0 1 14 0v1" /><circle cx="19" cy="8" r="2" /><path d="M22 20v-1a4 4 0 0 0-2-3.46" /></template>
    <template v-else-if="name === 'subscription'"><path d="M4 6h16v12H4z" /><path d="M4 10h16" /><path d="M8 14h4" /></template>
    <template v-else-if="name === 'plans'"><path d="M4 5h16v14H4z" /><path d="M8 9h8M8 13h5" /><path d="M17 2v3M7 2v3" /></template>
    <template v-else-if="name === 'instances'"><rect x="3" y="4" width="18" height="6" rx="2" /><rect x="3" y="14" width="18" height="6" rx="2" /><path d="M7 7h.01M7 17h.01" /></template>
    <template v-else-if="name === 'monitor'"><path d="M3 12h4l2-7 4 14 2-7h6" /></template>
    <template v-else-if="name === 'analytics'"><path d="M4 20V10M10 20V4M16 20v-8M22 20H2" /></template>
    <template v-else-if="name === 'accounting'"><path d="M4 4h16v16H4z" /><path d="M8 9h8M8 13h8M8 17h4" /></template>
    <template v-else-if="name === 'operations'"><path d="M12 2v4M12 18v4M4.93 4.93l2.83 2.83M16.24 16.24l2.83 2.83M2 12h4M18 12h4M4.93 19.07l2.83-2.83M16.24 7.76l2.83-2.83" /><circle cx="12" cy="12" r="4" /></template>
    <template v-else-if="name === 'jobs'"><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></template>
    <template v-else-if="name === 'alerts'"><path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9" /><path d="M10 21h4" /></template>
    <template v-else-if="name === 'shield'"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" /><path d="M9 12l2 2 4-4" /></template>
    <template v-else-if="name === 'backup'"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" /><path d="M7 10l5 5 5-5" /><path d="M12 15V3" /></template>
    <template v-else-if="name === 'developer'"><path d="M8 6l-6 6 6 6M16 6l6 6-6 6M14 4l-4 16" /></template>
    <template v-else-if="name === 'settings'"><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.6 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.6a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9c.26.6.8 1 1.51 1H21a2 2 0 1 1 0 4h-.09c-.7 0-1.25.4-1.51 1z" /></template>
    <template v-else-if="name === 'search'"><circle cx="11" cy="11" r="7" /><path d="M21 21l-4.35-4.35" /></template>
    <template v-else-if="name === 'bell'"><path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9" /><path d="M10 21h4" /></template>
    <template v-else-if="name === 'menu'"><path d="M3 6h18M3 12h18M3 18h18" /></template>
    <template v-else-if="name === 'plus'"><path d="M12 5v14M5 12h14" /></template>
    <template v-else-if="name === 'refresh'"><path d="M21 12a9 9 0 1 1-3-6.7" /><path d="M21 3v6h-6" /></template>
    <template v-else-if="name === 'close'"><path d="M18 6L6 18M6 6l12 12" /></template>
    <template v-else-if="name === 'chevron-down'"><path d="M6 9l6 6 6-6" /></template>
    <template v-else-if="name === 'chevron-left'"><path d="M15 18l-6-6 6-6" /></template>
    <template v-else-if="name === 'chevron-right'"><path d="M9 18l6-6-6-6" /></template>
    <template v-else-if="name === 'check'"><path d="M20 6L9 17l-5-5" /></template>
    <template v-else-if="name === 'warning'"><path d="M10.3 3.9L1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z" /><path d="M12 9v4M12 17h.01" /></template>
    <template v-else-if="name === 'logout'"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" /><path d="M16 17l5-5-5-5M21 12H9" /></template>
    <template v-else-if="name === 'command'"><path d="M18 3a3 3 0 0 0-3 3v12a3 3 0 0 0 3 3 3 3 0 0 0 3-3 3 3 0 0 0-3-3H6a3 3 0 0 0-3 3 3 3 0 0 0 3 3 3 3 0 0 0 3-3V6a3 3 0 0 0-3-3 3 3 0 0 0-3 3 3 3 0 0 0 3 3h12a3 3 0 0 0 3-3 3 3 0 0 0-3-3z" /></template>
    <template v-else-if="name === 'book'"><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20" /><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z" /></template>
    <template v-else><circle cx="12" cy="12" r="9" /><path d="M12 8v4M12 16h.01" /></template>
  </svg>
</template>
