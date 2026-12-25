<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { useNotificationsStore } from '@/stores/notifications'
import { api, errorMessage } from '@/api/client'
import type { SearchResult } from '@/api/types'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppDrawer from '@/components/ui/AppDrawer.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import { formatRelative, titleCase } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const notifications = useNotificationsStore()

interface NavItem { label: string; to: string; icon: string; permission?: string }
interface NavSection { label: string; items: NavItem[] }

const navSections: NavSection[] = [
  { label: 'Overview', items: [{ label: 'Dashboard', to: '/', icon: 'dashboard' }, { label: 'Setup wizard', to: '/onboarding', icon: 'operations' }] },
  {
    label: 'Access',
    items: [
      { label: 'Users', to: '/users', icon: 'users', permission: 'user:read' },
      { label: 'Access profiles', to: '/access-profiles', icon: 'groups', permission: 'profile:read' },
      { label: 'Auth policies', to: '/auth-policies', icon: 'shield', permission: 'policy:read' },
      { label: 'Groups', to: '/groups', icon: 'groups', permission: 'user:read' },
      { label: 'Subscriptions', to: '/subscriptions', icon: 'subscription', permission: 'subscription:read' },
      { label: 'Subscription plans', to: '/plans', icon: 'plans', permission: 'subscription:read' },
    ],
  },
  {
    label: 'Infrastructure',
    items: [
      { label: 'Servers & agents', to: '/servers', icon: 'monitor', permission: 'server:read' },
      { label: 'Updates', to: '/updates', icon: 'operations', permission: 'update:read' },
      { label: 'Instances', to: '/instances', icon: 'instances', permission: 'instance:read' },
      { label: 'Certificates', to: '/certificates', icon: 'shield', permission: 'certificate:read' },
      { label: 'Firewall', to: '/firewall', icon: 'shield', permission: 'firewall:read' },
      { label: 'Ports', to: '/ports', icon: 'instances', permission: 'firewall:read' },
      { label: 'Port hopping', to: '/hopping', icon: 'operations', permission: 'firewall:read' },
      { label: 'Monitoring', to: '/monitoring', icon: 'monitor', permission: 'monitoring:read' },
      { label: 'Traffic analytics', to: '/analytics', icon: 'analytics', permission: 'usage:read' },
      { label: 'Reconciliation', to: '/reconciliation', icon: 'accounting', permission: 'usage:read' },
      { label: 'Operations', to: '/operations', icon: 'operations', permission: 'operations:read' },
      { label: 'Scheduled jobs', to: '/jobs', icon: 'jobs', permission: 'job:read' },
    ],
  },
  {
    label: 'Reliability',
    items: [
      { label: 'Alerts', to: '/alerts', icon: 'alerts', permission: 'monitoring:read' },
      { label: 'Alert rules', to: '/alert-rules', icon: 'alerts', permission: 'monitoring:read' },
      { label: 'Notification channels', to: '/notification-channels', icon: 'alerts', permission: 'monitoring:read' },
      { label: 'Backups & restore', to: '/backups', icon: 'backup', permission: 'backup:read' },
    ],
  },
  {
    label: 'Security',
    items: [
      { label: 'Security overview', to: '/security', icon: 'shield', permission: 'audit:read' },
      { label: 'Roles & permissions', to: '/roles', icon: 'shield', permission: 'role:read' },
      { label: 'API keys', to: '/api-keys', icon: 'developer', permission: 'apikey:write' },
      { label: 'Audit & events', to: '/audit', icon: 'book', permission: 'audit:read' },
    ],
  },
  {
    label: 'Developer',
    items: [
      { label: 'API explorer', to: '/api-explorer', icon: 'developer' },
      { label: 'Log viewer', to: '/logs', icon: 'book', permission: 'diagnostics:read' },
      { label: 'System settings', to: '/settings', icon: 'settings' },
    ],
  },
]

const visibleSections = computed(() => navSections
  .map((section) => ({ ...section, items: section.items.filter((item) => auth.can(item.permission)) }))
  .filter((section) => section.items.length > 0))

const searchQuery = ref('')
const searchResults = ref<SearchResult | null>(null)
const searchOpen = ref(false)
const searchLoading = ref(false)
let searchTimer: ReturnType<typeof setTimeout> | null = null
let searchAbort: AbortController | null = null

function runSearch() {
  const q = searchQuery.value.trim()
  if (q.length < 2) { searchResults.value = null; searchOpen.value = false; return }
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(async () => {
    if (searchAbort) searchAbort.abort()
    const controller = new AbortController()
    searchAbort = controller
    searchLoading.value = true
    try {
      searchResults.value = await api.get<SearchResult>('/search', { query: { q, limit: 8 }, signal: controller.signal })
      searchOpen.value = true
    } catch {
      searchResults.value = null
    } finally {
      searchLoading.value = false
    }
  }, 220)
}

function openHit(path?: string) {
  if (!path) return
  searchOpen.value = false
  searchQuery.value = ''
  searchResults.value = null
  router.push(path)
}

const paletteQuery = ref('')
interface Command { label: string; hint?: string; icon: string; run: () => void; permission?: string; keywords?: string }
const commands = computed<Command[]>(() => {
  const list: Command[] = [
    { label: 'Open dashboard', icon: 'dashboard', run: () => router.push('/'), keywords: 'home overview' },
    { label: 'Open setup wizard', icon: 'operations', run: () => router.push('/onboarding'), keywords: 'onboarding install instance profile subscription' },
    { label: 'Create user', icon: 'users', run: () => router.push({ path: '/users', query: { new: '1' } }), permission: 'user:write', keywords: 'new client' },
    { label: 'Open access profiles', icon: 'groups', run: () => router.push('/access-profiles'), permission: 'profile:read', keywords: 'profile instance link template' },
    { label: 'Create subscription', icon: 'subscription', run: () => router.push({ path: '/subscriptions', query: { new: '1' } }), permission: 'subscription:write', keywords: 'token' },
    { label: 'Open subscription plans', icon: 'plans', run: () => router.push('/plans'), permission: 'subscription:read' },
    { label: 'Open servers & agents', icon: 'monitor', run: () => router.push('/servers'), permission: 'server:read', keywords: 'nodes enrollment agents' },
    { label: 'Open updates', icon: 'operations', run: () => router.push('/updates'), permission: 'update:read', keywords: 'upgrade bundles plans agent update' },
    { label: 'Open notification channels', icon: 'alerts', run: () => router.push('/notification-channels'), permission: 'monitoring:read', keywords: 'webhook alerts delivery' },
    { label: 'Open instances', icon: 'instances', run: () => router.push('/instances'), permission: 'instance:read' },
    { label: 'View traffic analytics', icon: 'analytics', run: () => router.push('/analytics'), permission: 'usage:read', keywords: 'traffic usage' },
    { label: 'Open accounting reconciliation', icon: 'accounting', run: () => router.push('/reconciliation'), permission: 'usage:read', keywords: 'gaps conflicts' },
    { label: 'Open monitoring', icon: 'monitor', run: () => router.push('/monitoring'), permission: 'monitoring:read', keywords: 'cpu memory disk' },
    { label: 'Open alerts', icon: 'alerts', run: () => router.push('/alerts'), permission: 'monitoring:read', keywords: 'notifications' },
    { label: 'Open operation history', icon: 'operations', run: () => router.push('/operations'), permission: 'operations:read', keywords: 'timeline tasks' },
    { label: 'Open scheduled jobs', icon: 'jobs', run: () => router.push('/jobs'), permission: 'job:read' },
    { label: 'Open backups', icon: 'backup', run: () => router.push('/backups'), permission: 'backup:read', keywords: 'restore archive' },
    { label: 'Open system health', icon: 'monitor', run: () => router.push('/settings'), keywords: 'health info' },
    { label: 'Open API explorer', icon: 'developer', run: () => router.push('/api-explorer'), keywords: 'openapi' },
    { label: 'Open log viewer', icon: 'book', run: () => router.push('/logs'), permission: 'diagnostics:read' },
    { label: 'Open audit events', icon: 'book', run: () => router.push('/audit'), permission: 'audit:read' },
    { label: 'Open security overview', icon: 'shield', run: () => router.push('/security'), permission: 'audit:read' },
  ]
  return list.filter((c) => auth.can(c.permission))
})
const filteredCommands = computed(() => {
  const q = paletteQuery.value.trim().toLowerCase()
  if (!q) return commands.value
  return commands.value.filter((c) => `${c.label} ${c.keywords || ''}`.toLowerCase().includes(q))
})
function runCommand(cmd: Command) {
  ui.commandPaletteOpen = false
  paletteQuery.value = ''
  cmd.run()
}

const userMenuOpen = ref(false)
const breadcrumbs = computed(() => {
  const crumbs: Array<{ label: string; to?: string }> = []
  if (route.path !== '/') crumbs.push({ label: 'Home', to: '/' })
  const section = route.meta.section as string | undefined
  if (section) crumbs.push({ label: section })
  if (route.meta.title && route.path !== '/') crumbs.push({ label: route.meta.title as string })
  return crumbs
})

async function signOut() {
  await auth.logout()
  notifications.stopPolling()
  router.push('/login')
}

function onGlobalKey(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    ui.commandPaletteOpen = !ui.commandPaletteOpen
    if (ui.commandPaletteOpen) paletteQuery.value = ''
  }
  if (event.key === 'Escape') {
    ui.commandPaletteOpen = false
    searchOpen.value = false
    userMenuOpen.value = false
  }
}

function onDocumentClick(event: MouseEvent) {
  const target = event.target as HTMLElement
  if (!target.closest('.user-menu-wrap')) userMenuOpen.value = false
  if (!target.closest('.topbar-search') && !target.closest('.search-results')) searchOpen.value = false
}

const notifRefreshing = ref(false)
async function refreshNotifications() {
  notifRefreshing.value = true
  await notifications.refresh()
  notifRefreshing.value = false
}
async function readAlert(id: string) {
  try { await notifications.markRead(id) } catch (err) { ui.error('Unable to mark read', errorMessage(err)) }
}
async function dismissAlert(id: string) {
  try { await notifications.dismiss(id) } catch (err) { ui.error('Unable to dismiss', errorMessage(err)) }
}
async function ackAlert(id: string) {
  try { await notifications.acknowledge(id) } catch (err) { ui.error('Unable to acknowledge', errorMessage(err)) }
}

watch(() => route.fullPath, () => { ui.mobileNavOpen = false; searchOpen.value = false; userMenuOpen.value = false })

onMounted(() => {
  document.addEventListener('keydown', onGlobalKey)
  document.addEventListener('click', onDocumentClick)
  notifications.startPolling()
})
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onGlobalKey)
  document.removeEventListener('click', onDocumentClick)
  notifications.stopPolling()
  if (searchTimer) clearTimeout(searchTimer)
  if (searchAbort) searchAbort.abort()
})
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar" :class="{ collapsed: ui.sidebarCollapsed, 'mobile-open': ui.mobileNavOpen }" aria-label="Primary navigation">
      <div class="sidebar-brand">
        <span class="sidebar-brand-mark">H2</span>
        <span v-if="!ui.sidebarCollapsed">H2MP</span>
      </div>
      <nav class="sidebar-nav">
        <template v-for="section in visibleSections" :key="section.label">
          <div class="sidebar-section-label">{{ section.label }}</div>
          <router-link v-for="item in section.items" :key="item.to" :to="item.to" class="sidebar-link" :class="{ active: route.path === item.to || (item.to !== '/' && route.path.startsWith(item.to + '/')) }" :title="item.label">
            <span class="sidebar-icon"><AppIcon :name="item.icon" :size="17" /></span>
            <span class="sidebar-label">{{ item.label }}</span>
          </router-link>
        </template>
      </nav>
      <div class="sidebar-footer">
        <button type="button" class="sidebar-link" :aria-label="ui.sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'" @click="ui.toggleSidebar()">
          <span class="sidebar-icon"><AppIcon :name="ui.sidebarCollapsed ? 'chevron-right' : 'chevron-left'" :size="17" /></span>
          <span class="sidebar-label">{{ ui.sidebarCollapsed ? 'Expand' : 'Collapse sidebar' }}</span>
        </button>
      </div>
    </aside>

    <div class="main-area" :class="{ 'sidebar-collapsed': ui.sidebarCollapsed }">
      <header class="topbar">
        <button type="button" class="icon-button mobile-menu-button" aria-label="Open navigation" @click="ui.mobileNavOpen = !ui.mobileNavOpen">
          <AppIcon name="menu" />
        </button>
        <div class="topbar-search">
          <span class="search-icon"><AppIcon name="search" :size="16" /></span>
          <input v-model="searchQuery" type="search" :placeholder="$t('app.searchPlaceholder')" aria-label="Global search" autocomplete="off" @input="runSearch" @focus="searchOpen = !!searchResults" />
          <div v-if="searchOpen" class="card search-results">
            <div v-if="searchLoading" class="card-body small muted">Searching…</div>
            <template v-else-if="searchResults && searchResults.items.length">
              <button v-for="hit in searchResults.items" :key="`${hit.type}-${hit.id}`" type="button" class="palette-item" @click="openHit(hit.resource_at)">
                <AppIcon :name="hit.type === 'user' ? 'users' : hit.type === 'subscription' ? 'subscription' : hit.type === 'instance' ? 'instances' : hit.type === 'server' ? 'monitor' : hit.type === 'operation' ? 'operations' : 'book'" :size="16" />
                <span class="spacer">
                  <span class="strong">{{ hit.title }}</span>
                  <span class="small muted"> · {{ hit.type }}{{ hit.subtitle ? ' · ' + hit.subtitle : '' }}</span>
                </span>
                <AppBadge v-if="hit.status" :status="hit.status" />
              </button>
            </template>
            <div v-else class="card-body small muted">No matching resources</div>
          </div>
        </div>
        <div class="topbar-spacer" />
        <div class="topbar-actions">
          <button type="button" class="btn btn-sm btn-ghost" title="Command palette (Ctrl+K)" @click="ui.commandPaletteOpen = true">
            <AppIcon name="command" :size="15" /><span class="nowrap">Ctrl K</span>
          </button>
          <button type="button" class="icon-button" aria-label="Open notifications" @click="ui.notificationOpen = true">
            <AppIcon name="bell" />
            <span v-if="notifications.unread > 0" class="icon-badge">{{ notifications.unread > 99 ? '99+' : notifications.unread }}</span>
          </button>
          <div class="user-menu-wrap">
            <button type="button" class="user-menu" aria-haspopup="menu" :aria-expanded="userMenuOpen" @click="userMenuOpen = !userMenuOpen">
              <span class="avatar">{{ (auth.displayName || 'A').slice(0, 1).toUpperCase() }}</span>
              <span class="small strong">{{ auth.displayName }}</span>
              <AppIcon name="chevron-down" :size="14" />
            </button>
            <div v-if="userMenuOpen" class="card user-dropdown" role="menu">
              <div class="card-body tight">
                <div class="strong">{{ auth.me?.administrator.username }}</div>
                <div class="small muted">{{ (auth.me?.roles || []).map((r) => r.name).join(', ') }}</div>
                <div class="small muted">{{ auth.me?.tenant.name }}</div>
              </div>
              <div class="card-body tight">
                <router-link to="/settings" class="sidebar-link user-dropdown-link" role="menuitem">System settings</router-link>
                <button type="button" class="sidebar-link user-dropdown-link" role="menuitem" @click="signOut">
                  <span class="sidebar-icon"><AppIcon name="logout" :size="16" /></span>Sign out
                </button>
              </div>
            </div>
          </div>
        </div>
      </header>

      <main class="page-content">
        <nav v-if="route.path !== '/'" class="breadcrumbs" aria-label="Breadcrumbs">
          <template v-for="(crumb, idx) in breadcrumbs" :key="idx">
            <span v-if="idx > 0" class="separator">/</span>
            <router-link v-if="crumb.to && idx < breadcrumbs.length - 1" :to="crumb.to">{{ crumb.label }}</router-link>
            <span v-else>{{ crumb.label }}</span>
          </template>
        </nav>
        <router-view />
      </main>
    </div>

    <Teleport to="body">
      <div v-if="ui.commandPaletteOpen" class="overlay" @click.self="ui.commandPaletteOpen = false">
        <div class="palette" role="dialog" aria-modal="true" aria-label="Command palette">
          <input v-model="paletteQuery" class="palette-input" placeholder="Type a command or page…" aria-label="Command search" autofocus />
          <div class="palette-list">
            <button v-for="cmd in filteredCommands" :key="cmd.label" type="button" class="palette-item" @click="runCommand(cmd)">
              <AppIcon :name="cmd.icon" :size="17" />
              <span class="spacer strong">{{ cmd.label }}</span>
              <span class="small muted">{{ cmd.permission || 'available' }}</span>
            </button>
            <div v-if="filteredCommands.length === 0" class="empty-state">No matching commands</div>
          </div>
        </div>
      </div>
    </Teleport>

    <AppDrawer :open="ui.notificationOpen" title="Notification center" @close="ui.notificationOpen = false">
      <div class="row-between mb-3">
        <span class="small muted">{{ notifications.unread }} unread · last updated {{ formatRelative(notifications.lastUpdated) }}</span>
        <button type="button" class="btn btn-sm" :disabled="notifRefreshing" @click="refreshNotifications">Refresh</button>
      </div>
      <div v-if="notifications.error" class="alert-banner danger mb-3">{{ notifications.error }}</div>
      <div v-if="notifications.alerts.length === 0" class="empty-state">No active alerts</div>
      <div v-for="alert in notifications.alerts" :key="alert.id" class="notification-item" :class="{ unread: !alert.read }">
        <div class="spacer">
          <div class="row gap-1 mb-1">
            <AppBadge :status="alert.severity" :tone="alert.severity === 'critical' ? 'danger' : alert.severity === 'warning' ? 'warning' : 'info'" />
            <span class="small muted">{{ formatRelative(alert.starts_at) }}</span>
          </div>
          <div class="notification-title">{{ alert.summary }}</div>
          <div class="notification-meta">{{ titleCase(alert.status) }}</div>
          <div class="row mt-2">
            <button v-if="!alert.read" type="button" class="btn btn-sm" @click="readAlert(alert.id)">Mark read</button>
            <button v-if="alert.status === 'firing'" type="button" class="btn btn-sm" @click="ackAlert(alert.id)">Acknowledge</button>
            <button type="button" class="btn btn-sm" @click="dismissAlert(alert.id)">Dismiss</button>
          </div>
        </div>
      </div>
      <div class="mt-3"><router-link to="/alerts" class="btn btn-sm" @click="ui.notificationOpen = false">Open alert center</router-link></div>
    </AppDrawer>
  </div>
</template>

<style scoped>
.user-menu-wrap { position: relative; }
.user-dropdown { position: absolute; right: 0; top: 42px; width: 230px; z-index: 60; padding: 4px 0; }
.user-dropdown-link { color: var(--color-text); }
.search-results { position: absolute; top: 44px; left: 0; right: 0; z-index: 60; max-height: 420px; overflow-y: auto; padding: 6px; }
</style>
