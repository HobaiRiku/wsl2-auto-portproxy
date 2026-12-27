<script setup lang="ts">
import { computed } from 'vue'
import { NAlert, NCard, NTag, NTooltip } from 'naive-ui'
import type { MirroredPort } from './api'
import { useI18n } from './i18n'
import { useService } from './store'

const service = useService()
const { t } = useI18n()
const report = computed(() => service.status?.mirrored)
const ports = computed(() => report.value?.ports || [])
const emptyMessage = computed(() => {
  if (service.error) return t('overview.emptyOffline')
  if (service.status?.wsl.error) return t('overview.emptyError')
  if (!report.value) return t('mirrored.noScan')
  if (report.value.portsError) return t('network.unreadable')
  return t('mirrored.empty')
})
// No verdict is shown as a success: nothing here proves a port is reachable.
const verdictTypes: Record<string, 'default' | 'info' | 'warning' | 'error'> = {
  reserved: 'error', 'loopback-only': 'warning', 'internal-only': 'warning', conflict: 'error', 'firewall-not-checked': 'info', 'not-listening': 'warning'
}
const reasons = (port: MirroredPort) => (port.verdict === 'firewall-not-checked' ? [...port.reasons, port.verdict] : port.reasons)
</script>

<template>
  <NCard>
    <template #header>{{ t('mirrored.title') }} <NTooltip><template #trigger><span class="hint">?</span></template><div style="max-width: 420px">{{ t('mirrored.hint') }}</div></NTooltip></template>
    <NAlert v-if="report?.portsError" type="error" class="alert">{{ t('mirrored.portsUnreadable', { error: report.portsError }) }}</NAlert>
    <NAlert v-if="report?.windowsListenersError" type="warning" class="alert">{{ t('mirrored.listenersUnreadable', { error: report.windowsListenersError }) }}</NAlert>
    <NAlert v-if="report?.windowsAddressesError" type="warning" class="alert">{{ t('mirrored.addressesUnreadable', { error: report.windowsAddressesError }) }}</NAlert>
    <div class="table-wrap"><table class="mirrored-table"><thead><tr><th>{{ t('overview.protocol') }}</th><th>{{ t('overview.wslPort') }}</th><th>{{ t('mirrored.address') }}</th><th>{{ t('mirrored.verdict') }}</th><th>{{ t('mirrored.details') }}</th></tr></thead><tbody>
      <tr v-for="port in ports" :key="port.protocol + port.port">
        <td>{{ port.protocol.toUpperCase() }}</td>
        <td>{{ port.port }}</td>
        <td><div v-for="a in port.addresses" :key="a.address + a.family">{{ a.address }} <span class="muted tip">{{ t(`mirrored.scope.${a.scope}`) }} · {{ t(`mirrored.family.${a.family}`) }}</span></div><template v-if="!port.addresses.length">—</template></td>
        <td><NTag :type="verdictTypes[port.verdict] || 'default'" size="small" :bordered="false">{{ t(`mirrored.verdictText.${port.verdict}`) }}</NTag></td>
        <td class="wrap"><p v-for="reason in reasons(port)" :key="reason">{{ t(`mirrored.reason.${reason}`) }}</p><p v-for="owner in port.owners" :key="owner.pid" class="muted">{{ t('mirrored.owner', { process: owner.process || t('mirrored.unknownProcess'), pid: owner.pid, addresses: owner.addresses.join(', ') }) }}</p></td>
      </tr>
      <tr v-if="!ports.length"><td colspan="5" class="empty">{{ emptyMessage }}</td></tr>
    </tbody></table></div>
    <p class="muted tip">{{ t('mirrored.loopbackTip') }}</p>
  </NCard>
</template>
