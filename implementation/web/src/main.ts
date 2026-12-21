import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import { router } from './router'
import { i18n } from './i18n'
import './styles/main.css'

const app = createApp(App)
app.use(createPinia())
app.use(router)
app.use(i18n)
// Wait for the initial route before mounting so public pages never mount the
// authenticated shell (and its polling) for a single frame.
router.isReady().then(() => app.mount('#app'))
