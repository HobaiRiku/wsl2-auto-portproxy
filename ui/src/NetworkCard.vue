<script setup lang="ts">
import { computed, ref } from 'vue'
import { NAlert, NButton, NCard } from 'naive-ui'
import type { VersionValue } from './api'
import { useI18n } from './i18n'
import SwitchDialog from './SwitchDialog.vue'
import { useService } from './store'

const service = useService()
const { locale, t } = useI18n()
const report = computed(() => service.network)
const stopped = computed(() => report.value?.wslState === 'stopped')
const effective = computed(() => {
  const r = report.value
  if (!r) return ''
  if (stopped.value) return t('network.notRunning')
  if (r.effective === 'unknown') return t('network.unknown')
  return r.inferred ? t('network.inferred', { mode: r.effective }) : r.effective
})
const configured = computed(() => {
  const c = report.value?.configured
  if (!c) return ''
  return c.state === 'set' ? c.mode || '' : t(`network.${c.state}`)
})
const started = computed(() => {
  if (stopped.value) return t('network.notRunning')
  const at = report.value?.startedAt
  return at ? new Date(at).toLocaleString(locale.value, { dateStyle: 'medium', timeStyle: 'short' }) : t('network.unreadable')
})
const version = (v: VersionValue) => v.value || t('network.unreadable')
const statusKey = computed(() => (report.value?.status === 'not-running' && report.value.othersRunning ? 'others-running' : report.value?.status))
const alertType = computed(() => {
  if (report.value?.status === 'mismatch') return 'warning'
  return report.value?.status === 'match' && !report.value.inferred && !report.value.configured.issues.length ? 'success' : 'info'
})
// Without a known mode in use, both directions make sense.
const targets = computed(() => (['mirrored', 'nat'] as const).filter((mode) => stopped.value || report.value?.effective !== mode))
const target = ref<'mirrored' | 'nat' | null>(null)
</script>

<template>
  <NCard :title="t('network.title')">
    <template v-if="report">
      <dl class="facts">
        <div><dt>{{ t('network.effective') }}</dt><dd>{{ effective }}<small v-if="report.inferred && !stopped">{{ t('network.inferredHint') }}</small></dd></div>
        <div><dt>{{ t('network.configured') }}</dt><dd>{{ configured }}<small v-if="report.configured.error">{{ report.configured.error }}</small></dd></div>
        <div><dt>{{ t('network.started') }}</dt><dd>{{ started }}</dd></div>
        <div><dt>{{ t('network.windows') }}</dt><dd>{{ version(report.windows) }}<small v-if="report.windows.error">{{ report.windows.error }}</small></dd></div>
        <div><dt>{{ t('network.wsl') }}</dt><dd>{{ version(report.wsl) }}<small v-if="report.wsl.error">{{ report.wsl.error }}</small></dd></div>
      </dl>
      <NAlert v-if="report.configured.switchUnfinished" type="warning" class="alert">{{ t('switch.unfinished') }}<code class="command">{{ report.commands.restore }}</code></NAlert>
      <NAlert :type="alertType">
        <div v-for="issue in report.configured.issues" :key="issue.code">{{ t(`network.issue.${issue.code}`, { lines: issue.lines.join(', ') }) }}</div>
        <div>{{ t(`network.status.${statusKey}`) }} <template v-if="report.reason">{{ t(`network.reason.${report.reason}`) }}</template></div>
      </NAlert>
      <div class="actions"><NButton v-for="mode in targets" :key="mode" size="small" @click="target = mode">{{ t('switch.button', { mode }) }}</NButton></div>
      <SwitchDialog v-if="target" :mode="target" :commands="report.commands" @close="target = null" />
    </template>
    <span v-else class="muted">{{ service.networkError ? t('network.unavailable', { error: service.networkError }) : t('network.loading') }}</span>
  </NCard>
</template>
