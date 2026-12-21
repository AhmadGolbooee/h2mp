<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()

const username = ref('')
const password = ref('')
const tenantSlug = ref('default')
const showAdvanced = ref(false)
const totpCode = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const localError = ref('')
const mode = ref<'credentials' | 'totp' | 'change-password'>('credentials')
const busy = ref(false)


async function submitCredentials() {
  localError.value = ''
  if (!username.value.trim() || !password.value) {
    localError.value = 'Username and password are required'
    return
  }
  busy.value = true
  const result = await auth.login(username.value.trim(), password.value, tenantSlug.value.trim())
  busy.value = false
  if (result === 'totp') {
    mode.value = 'totp'
    return
  }
  if (result === 'error') return
  if (auth.me?.must_change_password) {
    mode.value = 'change-password'
    return
  }
  await finishLogin()
}

async function submitTotp() {
  localError.value = ''
  if (!totpCode.value.trim()) { localError.value = 'Enter the TOTP code'; return }
  busy.value = true
  const ok = await auth.verifyTotp(totpCode.value.trim())
  busy.value = false
  if (!ok) return
  if (auth.me?.must_change_password) { mode.value = 'change-password'; return }
  await finishLogin()
}

async function submitPasswordChange() {
  localError.value = ''
  if (newPassword.value.length < 12) { localError.value = 'New password must be at least 12 characters'; return }
  if (newPassword.value !== confirmPassword.value) { localError.value = 'Passwords do not match'; return }
  busy.value = true
  const ok = await auth.changePassword(password.value, newPassword.value)
  busy.value = false
  if (!ok) return
  password.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  await finishLogin()
}

async function finishLogin() {
  const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') ? route.query.redirect : '/'
  await router.replace(redirect)
}
</script>

<template>
  <div class="login-page">
    <div class="card login-card">
      <div class="login-brand">
        <span class="sidebar-brand-mark">H2</span>
        <div>
          <div class="login-title">H2MP Control Plane</div>
          <div class="small muted">Hysteria 2 management platform</div>
        </div>
      </div>

      <div v-if="auth.error || localError" class="alert-banner danger mb-4" role="alert">{{ localError || auth.error }}</div>

      <form v-if="mode === 'credentials'" class="stack-sm" @submit.prevent="submitCredentials">
        <div class="form-field">
          <label for="login-username">Username</label>
          <input id="login-username" v-model="username" class="input" autocomplete="username" required autofocus />
        </div>
        <div class="form-field">
          <label for="login-password">Password</label>
          <input id="login-password" v-model="password" type="password" class="input" autocomplete="current-password" required />
        </div>
        <button type="button" class="link-button small" @click="showAdvanced = !showAdvanced">Advanced: tenant slug</button>
        <div v-if="showAdvanced" class="form-field">
          <label for="login-tenant">Tenant slug</label>
          <input id="login-tenant" v-model="tenantSlug" class="input" autocomplete="organization" />
        </div>
        <button type="submit" class="btn btn-primary btn-lg btn-block mt-2" :disabled="busy">{{ busy ? 'Signing in…' : 'Sign in' }}</button>
      </form>

      <form v-else-if="mode === 'totp'" class="stack-sm" @submit.prevent="submitTotp">
        <div class="alert-banner">Two-factor verification is required. Enter the code from your authenticator app.</div>
        <div class="form-field">
          <label for="login-totp">TOTP code</label>
          <input id="login-totp" v-model="totpCode" class="input" inputmode="numeric" autocomplete="one-time-code" maxlength="10" required autofocus />
        </div>
        <button type="submit" class="btn btn-primary btn-lg btn-block" :disabled="busy">{{ busy ? 'Verifying…' : 'Verify' }}</button>
        <button type="button" class="btn btn-block" @click="mode = 'credentials'; auth.challengeId = ''">Back</button>
      </form>

      <form v-else class="stack-sm" @submit.prevent="submitPasswordChange">
        <div class="alert-banner warning">Your bootstrap password must be changed before using the control plane.</div>
        <div class="form-field">
          <label for="new-password">New password</label>
          <input id="new-password" v-model="newPassword" type="password" class="input" autocomplete="new-password" required />
        </div>
        <div class="form-field">
          <label for="confirm-password">Confirm new password</label>
          <input id="confirm-password" v-model="confirmPassword" type="password" class="input" autocomplete="new-password" required />
        </div>
        <button type="submit" class="btn btn-primary btn-lg btn-block" :disabled="busy">{{ busy ? 'Updating…' : 'Change password and continue' }}</button>
      </form>
      <p class="small muted mt-4 center">Session authentication uses secure HttpOnly cookies and CSRF protection; no tokens are stored in browser storage.</p>
    </div>
  </div>
</template>
