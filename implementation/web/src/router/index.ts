import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const routes = [
  { path: '/login', name: 'login', component: () => import('@/views/LoginView.vue'), meta: { public: true, title: 'Sign in' } },
  { path: '/', name: 'dashboard', component: () => import('@/views/DashboardView.vue'), meta: { title: 'Dashboard', section: 'Overview' } },
  { path: '/onboarding', name: 'onboarding', component: () => import('@/views/OnboardingView.vue'), meta: { title: 'Setup wizard', section: 'Overview' } },
  { path: '/users', name: 'users', component: () => import('@/views/UsersView.vue'), meta: { title: 'Users', section: 'Access', permission: 'user:read' } },
  { path: '/users/:id', name: 'user-detail', component: () => import('@/views/UserDetailView.vue'), meta: { title: 'User detail', section: 'Access', permission: 'user:read' } },
  { path: '/access-profiles', name: 'access-profiles', component: () => import('@/views/AccessProfilesView.vue'), meta: { title: 'Access profiles', section: 'Access', permission: 'profile:read' } },
  { path: '/auth-policies', name: 'auth-policies', component: () => import('@/views/AuthPoliciesView.vue'), meta: { title: 'Auth policies', section: 'Access', permission: 'policy:read' } },
  { path: '/groups', name: 'groups', component: () => import('@/views/GroupsView.vue'), meta: { title: 'Groups', section: 'Access', permission: 'user:read' } },
  { path: '/subscriptions', name: 'subscriptions', component: () => import('@/views/SubscriptionsView.vue'), meta: { title: 'Subscriptions', section: 'Access', permission: 'subscription:read' } },
  { path: '/subscriptions/:id', name: 'subscription-detail', component: () => import('@/views/SubscriptionDetailView.vue'), meta: { title: 'Subscription detail', section: 'Access', permission: 'subscription:read' } },
  { path: '/plans', name: 'plans', component: () => import('@/views/PlansView.vue'), meta: { title: 'Subscription plans', section: 'Access', permission: 'subscription:read' } },
  { path: '/servers', name: 'servers', component: () => import('@/views/ServersView.vue'), meta: { title: 'Servers & agents', section: 'Infrastructure', permission: 'server:read' } },
  { path: '/updates', name: 'updates', component: () => import('@/views/UpdatesView.vue'), meta: { title: 'Updates', section: 'Infrastructure', permission: 'update:read' } },
  { path: '/instances', name: 'instances', component: () => import('@/views/InstancesView.vue'), meta: { title: 'Instances', section: 'Infrastructure', permission: 'instance:read' } },
  { path: '/instances/:id', name: 'instance-detail', component: () => import('@/views/InstanceDetailView.vue'), meta: { title: 'Instance detail', section: 'Infrastructure', permission: 'instance:read' } },
  { path: '/certificates', name: 'certificates', component: () => import('@/views/CertificatesView.vue'), meta: { title: 'Certificates', section: 'Infrastructure', permission: 'certificate:read' } },
  { path: '/firewall', name: 'firewall', component: () => import('@/views/FirewallView.vue'), meta: { title: 'Firewall', section: 'Infrastructure', permission: 'firewall:read' } },
  { path: '/ports', name: 'ports', component: () => import('@/views/PortsView.vue'), meta: { title: 'Port management', section: 'Infrastructure', permission: 'firewall:read' } },
  { path: '/hopping', name: 'hopping', component: () => import('@/views/HoppingView.vue'), meta: { title: 'Port hopping', section: 'Infrastructure', permission: 'firewall:read' } },
  { path: '/monitoring', name: 'monitoring', component: () => import('@/views/MonitoringView.vue'), meta: { title: 'Monitoring', section: 'Infrastructure', permission: 'monitoring:read' } },
  { path: '/analytics', name: 'analytics', component: () => import('@/views/AnalyticsView.vue'), meta: { title: 'Traffic analytics', section: 'Infrastructure', permission: 'usage:read' } },
  { path: '/reconciliation', name: 'reconciliation', component: () => import('@/views/ReconciliationView.vue'), meta: { title: 'Reconciliation', section: 'Infrastructure', permission: 'usage:read' } },
  { path: '/operations', name: 'operations', component: () => import('@/views/OperationsView.vue'), meta: { title: 'Operations', section: 'Infrastructure', permission: 'operations:read' } },
  { path: '/jobs', name: 'jobs', component: () => import('@/views/JobsView.vue'), meta: { title: 'Scheduled jobs', section: 'Infrastructure', permission: 'job:read' } },
  { path: '/alerts', name: 'alerts', component: () => import('@/views/AlertsView.vue'), meta: { title: 'Alerts', section: 'Reliability', permission: 'monitoring:read' } },
  { path: '/alert-rules', name: 'alert-rules', component: () => import('@/views/AlertRulesView.vue'), meta: { title: 'Alert rules', section: 'Reliability', permission: 'monitoring:read' } },
  { path: '/notification-channels', name: 'notification-channels', component: () => import('@/views/NotificationChannelsView.vue'), meta: { title: 'Notification channels', section: 'Reliability', permission: 'monitoring:read' } },
  { path: '/backups', name: 'backups', component: () => import('@/views/BackupsView.vue'), meta: { title: 'Backups & restore', section: 'Reliability', permission: 'backup:read' } },
  { path: '/security', name: 'security', component: () => import('@/views/SecurityView.vue'), meta: { title: 'Security overview', section: 'Security', permission: 'audit:read' } },
  { path: '/roles', name: 'roles', component: () => import('@/views/RolesView.vue'), meta: { title: 'Roles & permissions', section: 'Security', permission: 'role:read' } },
  { path: '/api-keys', name: 'api-keys', component: () => import('@/views/APIKeysView.vue'), meta: { title: 'API keys', section: 'Security', permission: 'apikey:write' } },
  { path: '/audit', name: 'audit', component: () => import('@/views/AuditView.vue'), meta: { title: 'Audit & events', section: 'Security', permission: 'audit:read' } },
  { path: '/api-explorer', name: 'api-explorer', component: () => import('@/views/ApiExplorerView.vue'), meta: { title: 'API explorer', section: 'Developer' } },
  { path: '/logs', name: 'logs', component: () => import('@/views/LogsView.vue'), meta: { title: 'Log viewer', section: 'Developer', permission: 'diagnostics:read' } },
  { path: '/settings', name: 'settings', component: () => import('@/views/SettingsView.vue'), meta: { title: 'System settings', section: 'Developer' } },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (!auth.initialized) await auth.fetchMe()
  if (to.meta.public) {
    if (to.name === 'login' && auth.authenticated) return { path: '/' }
    return true
  }
  if (!auth.authenticated) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }
  const permission = to.meta.permission as string | undefined
  if (permission && !auth.can(permission)) {
    return { path: '/' }
  }
  return true
})
