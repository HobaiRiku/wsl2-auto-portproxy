<script setup lang="ts">
import { computed, ref } from 'vue'
import { NAlert, NButton, NCard, NTag, NTooltip } from 'naive-ui'
import type { DialogRequest, PortRow } from './api'
import PortDialog from './PortDialog.vue'
import { useI18n } from './i18n'
import { useService } from './store'

const emit = defineEmits<{ rules: [] }>()
const service = useService()
const { locale, t } = useI18n()
const report = computed(() => service.ports)
const mirrored = computed(() => report.value?.mode === 'mirrored')
const firewall = computed(() => report.value?.firewall)
const dialog = ref<DialogRequest | null>(null)
const selected = ref('')

const key = (row: PortRow) => `${row.protocol}/${row.port}/${row.wslPort}/${row.mapped}/${row.state}`
const proxies = (row: PortRow) => (mirrored.value && !row.mapped ? [] : service.status?.proxies || []).filter((p) => p.protocol === row.protocol && p.listen.endsWith(`:${row.port}`))
const details = computed(() => {
  const row = report.value?.ports.find((r) => key(r) === selected.value)
  return row ? proxies(row) : []
})
// A firewall verdict is never shown as a success: it was not tested.
const stateTypes: Record<string, 'success' | 'default' | 'info' | 'warning' | 'error'> = {
  forwarded: 'success', chained: 'error', management: 'error', 'ignored-port': 'error', off: 'default', 'udp-disabled': 'default', 'no-ipv4': 'warning', 'ports-unreadable': 'warning', 'owners-unreadable': 'warning', partial: 'warning', blocked: 'warning', 'not-listening': 'warning', conflict: 'warning',
  reserved: 'error', 'loopback-only': 'warning', 'internal-only': 'warning', 'firewall-blocked': 'warning', 'firewall-partial': 'info', 'firewall-allowed': 'info'
}
// Mappings have their own notes only where the state alone does not explain it.
const noted = ['blocked', 'loopback-only', 'no-ipv4', 'conflict', 'reserved', 'chained', 'ignored-port']
const group = (row: PortRow) => (row.mapped ? 'mapping.state' : mirrored.value ? 'mirrored.verdictText' : 'decision')
const stateText = (row: PortRow) => t(`${group(row)}.${row.state}`)
const access = (row: PortRow) => (row.access === 'limited' && row.sources.length ? row.sources.join(', ') : t(`ports.access.${row.access}`))
function notes(row: PortRow): string[] {
  const out = row.reasons.map((reason) => t(`mirrored.reason.${reason}`, { port: row.wslPort }))
  if (row.mapped) {
    if (row.protocol === 'udp') out.push(t('mapping.udpLimit'))
    const oversize = proxies(row).reduce((sum, p) => sum + (p.oversize || 0), 0)
    if (oversize) out.push(t('mapping.oversize', { n: oversize }))
    return noted.includes(row.state) ? [t(`mapping.note.${row.state}`), ...out] : out
  }
  const f = row.firewall
  if (row.state === 'unknown' && !f && firewall.value?.state !== 'ok') out.push(t('ports.firewallUnread'))
  if (!f) return out
  if (f.verdict !== 'blocked' || f.reasons.length) out.push(...f.reasons.map((reason) => t(`ports.firewallReason.${reason}`)))
  if (f.verdict === 'blocked' && !f.reasons.length) out.push(t('ports.noRule'))
  if (f.profiles?.length) out.push(t('ports.onlyProfiles', { profiles: f.profiles.map((name) => t(`ports.profile.${name}`)).join(', ') }))
  if (f.localAddresses?.length) out.push(t('ports.onlyLocal', { addresses: f.localAddresses.join(', ') }))
  if (f.except?.length) out.push(t('ports.except', { sources: f.except.join(', ') }))
  if (f.rules.length) out.push(t('ports.byRules', { rules: f.rules.join(', ') }))
  return out
}
const allowlistText = (sources: string[]) => (sources.length ? sources.join(', ') : t('ports.access.local'))
const checkedAt = computed(() => {
  const at = firewall.value?.checkedAt
  return at ? new Date(at).toLocaleTimeString(locale.value) : '—'
})
const emptyMessage = computed(() => {
  if (service.error) return t('ports.emptyOffline')
  const wsl = service.status?.wsl
  if (wsl?.error) return t('ports.emptyError')
  if (wsl?.state === 'stopped') return t('ports.emptyStopped')
  if (!report.value) return t('network.loading')
  if (!report.value.mode) return t('ports.emptyMode', { mode: wsl?.networkMode || '—' })
  if (report.value.portsError) return t('network.unreadable')
  return t(mirrored.value ? 'mirrored.empty' : 'ports.emptyNone')
})
async function saved() {
  dialog.value = null
  await Promise.all([service.refresh(), service.loadPorts()])
}
</script>

<template>
  <div class="page-title"><div><h1>{{ t('ports.title') }}</h1><p>{{ t('ports.description') }}</p></div><NButton @click="emit('rules')">{{ t('ports.editRules') }}</NButton></div>
  <NAlert v-if="service.portsError && !service.error" type="error" class="alert">{{ service.portsError }}</NAlert>
  <NAlert v-if="mirrored" type="info" class="alert" :title="t('ports.mirroredTitle')">{{ t('ports.mirroredBody') }}</NAlert>
  <NAlert v-if="report?.portsError" type="error" class="alert">{{ t('mirrored.portsUnreadable', { error: report.portsError }) }}</NAlert>
  <NAlert v-if="report?.windowsListenersError" type="warning" class="alert">{{ t('mirrored.listenersUnreadable', { error: report.windowsListenersError }) }}</NAlert>
  <NAlert v-if="report?.windowsAddressesError" type="warning" class="alert">{{ t('mirrored.addressesUnreadable', { error: report.windowsAddressesError }) }}</NAlert>
  <div class="table-wrap"><table class="ports-table"><thead><tr>
    <th>{{ t('ports.protocol') }}</th>
    <th>{{ t('ports.port') }} <NTooltip><template #trigger><span class="hint">?</span></template><div style="max-width: 360px">{{ t('ports.portHint') }}</div></NTooltip></th>
    <th>WSL</th><th>{{ t('ports.handler') }}</th><th>{{ t('ports.state') }}</th><th>{{ t('ports.sources') }}</th><th>{{ t('ports.notes') }}</th>
  </tr></thead><tbody>
    <tr v-for="row in report?.ports || []" :key="key(row)" :class="{ selected: selected === key(row) }">
      <td>{{ row.protocol.toUpperCase() }}</td>
      <td><button v-if="proxies(row).length" class="row-select" :title="t('ports.details')" @click="selected = selected === key(row) ? '' : key(row)">{{ row.port }}</button><template v-else>{{ row.port }}</template></td>
      <td><template v-if="!mirrored || row.mapped">{{ row.wslPort }}</template><div v-for="a in row.addresses" :key="a.address + a.family">{{ a.address }} <span class="muted tip">{{ t(`mirrored.scope.${a.scope}`) }} · {{ t(`mirrored.family.${a.family}`) }}</span></div></td>
      <td>{{ t(`ports.handledBy.${row.handler || 'none'}`) }}</td>
      <td class="state"><NTag :type="stateTypes[row.state] || 'default'" size="small" :bordered="false">{{ stateText(row) }}</NTag></td>
      <td class="sources-cell">{{ access(row) }}</td>
      <td class="wrap">
        <p v-for="proxy in proxies(row)" :key="proxy.id" :class="proxy.error ? 'error' : 'muted'">{{ proxy.listen }} → {{ proxy.target }} · {{ t(`state.${proxy.state}`) }} · {{ t('ports.sessions', { n: proxy.activeConnections }) }}<template v-if="proxy.error"><br />{{ proxy.error }}</template></p>
        <p v-for="note in notes(row)" :key="note">{{ note }}</p>
        <p v-if="row.unusedAllowlist" class="error">{{ t('ports.unusedAllowlist', { sources: allowlistText(row.unusedAllowlist) }) }}</p>
        <p v-for="owner in row.owners" :key="owner.pid" class="muted">{{ t('mirrored.owner', { process: owner.process || t('mirrored.unknownProcess'), pid: owner.pid, addresses: owner.addresses.join(', ') }) }}</p>
        <div class="row-actions">
          <NButton v-if="row.handler === 'wslpp'" size="tiny" @click="dialog = { kind: 'sources', row }">{{ t('ports.setSources') }}</NButton>
          <NButton v-if="mirrored && !row.mapped && row.commands.allow" size="tiny" @click="dialog = { kind: 'allow', row }">{{ t('ports.allow') }}</NButton>
          <NButton v-if="mirrored && !row.mapped && row.commands.revoke" size="tiny" @click="dialog = { kind: 'revoke', row }">{{ t('ports.revoke') }}</NButton>
        </div>
      </td>
    </tr>
    <tr v-if="!report?.ports.length"><td colspan="7" class="empty">{{ emptyMessage }}</td></tr>
  </tbody></table></div>
  <p v-if="report?.ports.some((row) => row.mapped)" class="muted tip">{{ t('mapping.hint') }}</p>
  <p v-if="mirrored" class="muted tip">{{ t('mirrored.loopbackTip') }}</p>
  <NCard v-if="details.length" :title="t('ports.details')" class="details"><div v-for="proxy in details" :key="proxy.id"><p>{{ proxy.listen }} → {{ proxy.target }}</p><p>{{ t('ports.traffic', { in: proxy.bytesIn, out: proxy.bytesOut, dropped: proxy.dropped }) }}</p></div></NCard>
  <NCard v-if="report && firewall" class="details" :title="t('ports.rulesTitle')">
    <template #header-extra><span class="muted tip">{{ t('ports.checkedAt', { time: checkedAt }) }}</span>&nbsp;<NButton size="small" :loading="service.portsBusy" @click="service.loadPorts(true)">{{ t('ports.recheck') }}</NButton></template>
    <NAlert v-if="firewall.state !== 'ok'" type="warning" class="alert">
      {{ t(`ports.firewallState.${firewall.state}`) }} <template v-if="firewall.error">{{ firewall.error }}</template>
      <template v-if="firewall.state === 'unreadable'"><p>{{ t('ports.checkManually') }}</p><code class="command">{{ firewall.checkCommand }}</code></template>
    </NAlert>
    <NAlert v-if="firewall.localRulesIgnored" type="warning" class="alert">{{ t('ports.firewallReason.policy') }}</NAlert>
    <p>{{ t(`ports.programRule.${firewall.programRule}`) }}</p>
    <div v-if="report.rules.length" class="table-wrap"><table class="ports-table"><thead><tr><th>{{ t('ports.rule') }}</th><th>{{ t('ports.sources') }}</th><th>{{ t('ports.notes') }}</th></tr></thead><tbody>
      <tr v-for="rule in report.rules" :key="rule.name"><td>{{ rule.name }}</td><td class="sources-cell">{{ rule.sources.length ? rule.sources.join(', ') : t('ports.access.everyone') }}</td><td class="wrap">
        <p v-if="!rule.enabled">{{ t('ports.ruleDisabled') }}</p>
        <p v-if="report.mode === 'nat'">{{ t('ports.ruleUnused') }}</p>
        <p v-if="mirrored && !rule.listening">{{ t('ports.ruleIdle') }}</p>
        <NButton size="tiny" @click="dialog = { kind: 'rule', rule }">{{ t('ports.revoke') }}</NButton>
      </td></tr>
    </tbody></table></div>
    <p v-else-if="firewall.state === 'ok'" class="muted">{{ t('ports.noRules') }}</p>
  </NCard>
  <PortDialog v-if="dialog" :request="dialog" :cleans-all="!mirrored" @close="dialog = null" @saved="saved" />
</template>
