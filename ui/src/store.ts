import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api, type NetworkReport, type PortsReport, type Status, type LogEntry } from './api'
import { translate } from './i18n'

export const useService = defineStore('service', () => {
  const status = ref<Status | null>(null)
  const logs = ref<LogEntry[]>([])
  const network = ref<NetworkReport | null>(null)
  const networkError = ref('')
  const networkBusy = ref(false)
  const ports = ref<PortsReport | null>(null)
  const portsError = ref('')
  const portsBusy = ref(false)
  const error = ref('')
  const busy = ref(false)
  async function refresh() {
    if (busy.value) return
    busy.value = true
    try {
      const next = await api.status()
      status.value = next
      error.value = ''
    } catch (err) {
      error.value = err instanceof Error ? err.message : translate('app.connectFailed')
    } finally { busy.value = false }
  }
  async function loadNetwork() {
    if (networkBusy.value) return
    networkBusy.value = true
    try {
      network.value = await api.network()
      networkError.value = ''
    } catch (err) {
      network.value = null
      networkError.value = err instanceof Error ? err.message : translate('app.connectFailed')
    } finally { networkBusy.value = false }
  }
  async function loadPorts(refresh = false) {
    if (portsBusy.value) return
    portsBusy.value = true
    try {
      ports.value = await api.ports(refresh)
      portsError.value = ''
    } catch (err) {
      ports.value = null
      portsError.value = err instanceof Error ? err.message : translate('app.connectFailed')
    } finally { portsBusy.value = false }
  }
  async function loadLogs() { logs.value = await api.logs() }
  return { status, logs, network, networkError, ports, portsError, portsBusy, error, busy, refresh, loadNetwork, loadPorts, loadLogs }
})
