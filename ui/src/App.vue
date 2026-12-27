<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watchEffect } from 'vue'
import { NAlert, NButton, NCard, NConfigProvider, NSelect, NSpin, NTag } from 'naive-ui'
import ConfigEditor from './ConfigEditor.vue'
import NetworkCard from './NetworkCard.vue'
import PortsPage from './PortsPage.vue'
import { naiveLocales, useI18n, type LocaleSetting } from './i18n'
import { useService } from './store'

const service = useService()
const { locale, setting, setLocale, t } = useI18n()
const tab = ref('overview')
const tabs = computed(() => (['overview', 'ports', 'config', 'logs'] as const).map((id) => ({ id, label: t(`app.tabs.${id}`) })))
// Language names stay in their own language so they are recognizable in any UI language.
const localeOptions = computed(() => [
  { label: t('app.system'), value: 'system' },
  { label: '中文', value: 'zh-CN' },
  { label: 'English', value: 'en' },
  { label: '日本語', value: 'ja' }
])
watchEffect(() => { document.documentElement.lang = locale.value })
const editorError = ref('')
const rows = computed(() => service.status?.proxies || [])
// One Windows port has a row per listen address; count it once.
const countPorts = (state: string) => new Set(rows.value.filter((row) => row.state === state).map((row) => `${row.protocol}/${row.listen.split(':').pop()}`)).size
const label = (state: string) => t(`state.${state}`)
// Codes this version has no translation for fall back to the English advice.
const scanHint = computed(() => {
  const wsl = service.status?.wsl
  return wsl?.errorCode === 'entry-timeout' ? t('app.entryTimeoutHint') : wsl?.hint
})
const now = ref(Date.now())
const lastScan = computed(() => {
  const at = service.status?.wsl.lastScan
  return at ? new Date(at).toLocaleTimeString(locale.value) : '—'
})
// Scans run every 2s; no fresh result for 10s means the loop is not running.
const scanState = computed<'running' | 'error' | 'stopped'>(() => {
  if (service.error) return 'stopped'
  if (service.status?.wsl.error) return 'error'
  const at = service.status?.wsl.lastScan
  return at && now.value - new Date(at).getTime() <= 10000 ? 'running' : 'stopped'
})
let timer: ReturnType<typeof setInterval>
let clock: ReturnType<typeof setInterval>

// The network and firewall checks may take seconds; they must not hold up
// the status poll.
function refresh() {
  if (tab.value === 'overview') void service.loadNetwork()
  if (tab.value === 'ports') void service.loadPorts()
  return service.refresh()
}
async function selectTab(id: string) {
  tab.value = id
  if (id === 'overview') void service.loadNetwork()
  if (id === 'ports') void service.loadPorts()
  if (id === 'logs') {
    try { await service.loadLogs(); editorError.value = '' } catch (err) { editorError.value = String(err) }
  }
}
onMounted(async () => {
  await refresh()
  timer = setInterval(() => { void refresh() }, 3000)
  clock = setInterval(() => { now.value = Date.now() }, 1000)
})
onUnmounted(() => { clearInterval(timer); clearInterval(clock) })
</script>

<template>
  <NConfigProvider :locale="naiveLocales[locale].locale" :date-locale="naiveLocales[locale].date" :theme-overrides="{ common: { primaryColor: '#176b54', primaryColorHover: '#218769', borderRadius: '8px' } }">
    <div class="shell">
      <header>
        <div class="brand"><img src="/icon.svg" alt="" /><div><strong>wslpp</strong><span>{{ t('app.subtitle') }}</span></div></div>
        <div class="header-right">
          <span class="scan-status" :title="t('app.lastScan', { time: lastScan })"><NSpin v-if="scanState === 'running'" :size="14" /><span v-else :class="['scan-flag', scanState]">{{ scanState === 'error' ? t('app.scanError') : t('app.scanStopped') }}</span>{{ t('app.scan', { time: lastScan }) }}</span>
          <NTag :type="service.error ? 'warning' : 'success'" :bordered="false">{{ service.error ? t('app.disconnected') : t('app.connected') }}</NTag>
          <NSelect :value="setting" :options="localeOptions" size="small" class="locale" :aria-label="t('app.language')" @update:value="(v: LocaleSetting) => setLocale(v)" />
          <NButton :loading="service.busy" @click="refresh">{{ t('app.refresh') }}</NButton>
        </div>
      </header>
      <nav :aria-label="t('app.nav')"><button v-for="item in tabs" :key="item.id" :class="{ active: tab === item.id }" @click="selectTab(item.id)">{{ item.label }}</button></nav>
      <main>
        <NAlert v-if="service.error" type="warning" class="alert" :title="t('app.unreachable')">{{ service.error }}</NAlert>
        <NAlert v-if="scanState === 'error'" type="error" class="alert" :title="t('app.scanError')">{{ service.status?.wsl.error }}<p v-if="scanHint">{{ scanHint }}</p></NAlert>
        <NAlert v-if="service.status?.configError" type="error" class="alert" :title="t('app.configNotApplied')">{{ service.status.configError }}</NAlert>
        <NAlert v-if="tab !== 'ports' && service.status?.wsl.networkMode === 'mirrored'" type="info" class="alert" :title="t('app.mirroredTitle')">{{ t('app.mirroredBody') }}</NAlert>
        <section v-if="tab === 'overview'">
          <div class="page-title"><div><h1>{{ t('overview.title') }}</h1><p>{{ t('overview.description') }}</p></div><span class="muted">{{ service.status?.version || '—' }}</span></div>
          <div class="summary">
            <NCard :title="t('overview.distro')"><strong class="value">{{ service.status?.wsl.distro || t('overview.waiting') }}</strong><p>{{ label(service.status?.wsl.state || 'unknown') }}</p></NCard>
            <NCard :title="t('overview.network')"><strong class="value">{{ service.status?.wsl.networkMode || '—' }}</strong><p>{{ service.status?.wsl.ip || t('overview.noTarget') }}</p></NCard>
            <NCard :title="t('overview.listening')"><strong class="value">{{ countPorts('active') }}</strong><p>{{ t('overview.blockedCount', { n: countPorts('blocked') }) }}</p></NCard>
          </div>
          <NetworkCard />
        </section>
        <section v-else-if="tab === 'ports'">
          <PortsPage @rules="selectTab('config')" />
        </section>
        <section v-else-if="tab === 'logs'">
          <div class="page-title"><div><h1>{{ t('logs.title') }}</h1><p>{{ t('logs.description') }}</p></div><NButton @click="selectTab('logs')">{{ t('logs.refresh') }}</NButton></div>
          <NAlert v-if="editorError" type="error" class="alert">{{ editorError }}</NAlert>
          <NCard><div v-if="!service.logs.length" class="empty">{{ t('logs.empty') }}</div><ol class="logs"><li v-for="(entry, index) in service.logs" :key="index"><time>{{ new Date(entry.time).toLocaleTimeString(locale) }}</time><NTag size="small" :bordered="false">{{ entry.level }}</NTag><span>{{ entry.message }}</span></li></ol></NCard>
        </section>
        <section v-show="tab === 'config'"><ConfigEditor :offline="!!service.error" :discovered="service.status?.discovered || []" @saved="service.refresh" /></section>
      </main>
      <footer>Windows → WSL · TCP / UDP</footer>
    </div>
  </NConfigProvider>
</template>
