import { translate } from './i18n'

export interface ProxyStatus {
  id: string
  protocol: 'tcp' | 'udp'
  listen: string
  target: string
  state: string
  activeConnections: number
  bytesIn: number
  bytesOut: number
  dropped: number
  oversize?: number
  error?: string
}
export interface Discovered {
  protocol: 'tcp' | 'udp'
  port: number
  decision: 'forwarded' | 'partial' | 'blocked' | 'ignored' | 'udp-disabled' | 'not-predefined' | 'conflict' | 'not-listening'
  local?: number[]
}
export interface FirewallAccess {
  verdict: 'blocked' | 'partial' | 'allowed' | 'unknown'
  reasons: string[]
  sources: string[]
  except?: string[]
  localAddresses?: string[]
  profiles?: string[]
  rules: string[]
}
export interface PortRow {
  protocol: 'tcp' | 'udp'
  // The port other devices connect to.
  port: number
  wslPort: number
  handler: 'wslpp' | 'wsl' | ''
  addresses: { address: string; scope: string; family: string }[]
  state: string
  access: 'everyone' | 'limited' | 'local' | 'none' | 'unknown'
  sources: string[]
  reasons: string[]
  owners: { pid: number; process?: string; addresses: string[]; confirmed: boolean }[]
  firewall?: FirewallAccess
  // A port mapping in mirrored mode: the config decides, not the firewall.
  mapped: boolean
  rule: boolean
  unusedAllowlist?: string[]
  commands: { allow?: string; revoke?: string; powershell?: string }
}
export interface PortRule { name: string; protocol: 'tcp' | 'udp'; port: number; sources: string[]; enabled: boolean; listening: boolean; revoke: string }
export type DialogRequest = { kind: 'sources' | 'allow' | 'revoke'; row: PortRow } | { kind: 'rule'; rule: PortRule }
export interface PortsReport {
  mode: 'nat' | 'mirrored' | ''
  ports: PortRow[]
  firewall: {
    state: 'ok' | 'reading' | 'unreadable' | 'unsupported'
    error?: string
    checkedAt?: string
    localRulesIgnored: boolean
    programRule: 'present' | 'missing' | 'unknown'
    checkCommand: string
  }
  rules: PortRule[]
  portsError?: string
  windowsListenersError?: string
  windowsAddressesError?: string
}
export interface VersionValue { value?: string; error?: string }
export interface NetworkReport {
  wslState: string
  distro: string
  othersRunning: boolean
  effective: string
  inferred: boolean
  configured: { state: 'set' | 'unset' | 'missing' | 'ambiguous' | 'unreadable'; mode?: string; path?: string; issues: { code: string; lines: number[] }[]; error?: string; switchUnfinished?: boolean }
  startedAt?: string
  windows: VersionValue
  wsl: VersionValue
  status: 'match' | 'mismatch' | 'not-running' | 'unknown'
  reason?: string
  // Texts to copy; the API cannot switch the mode.
  commands: Record<string, string>
}
export interface Status {
  version: string
  startedAt: string
  configError?: string
  wsl: { state: string; distro: string; ip: string; networkMode: string; lastScan?: string; error?: string; errorCode?: string; hint?: string }
  discovered: Discovered[]
  proxies: ProxyStatus[]
}
export interface ConfigDocument {
  revision: string
  config: Record<string, unknown>
  // Present when the file on disk failed validation; config is then the last valid one.
  rejected?: { text: string; error: string }
}
export interface Distro { name: string; default: boolean; version: string }
export interface LogEntry { time: string; level: string; message: string }

export class APIError extends Error {
  constructor(public status: number, message: string) { super(message) }
}
async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetch(`/api${path}`, { ...options, credentials: 'same-origin', cache: 'no-store',
    headers: { 'Content-Type': 'application/json', ...options.headers } })
  if (!response.ok) {
    const body = (await response.json().catch(() => ({}))) as { error?: string }
    throw new APIError(response.status, body.error || translate('app.requestFailed', { status: response.status }))
  }
  return response.json() as Promise<T>
}
export const api = {
  status: () => request<Status>('/status'),
  config: () => request<ConfigDocument>('/config'),
  // Preserve editor text so the server can reject duplicate JSON fields.
  save: (revision: string, configJSON: string) => request<ConfigDocument>('/config', {
    method: 'PUT', body: `{"revision":${JSON.stringify(revision)},"config":${configJSON}}`
  }),
  logs: () => request<LogEntry[]>('/logs'),
  network: () => request<NetworkReport>('/network'),
  // Read-only, like the whole API except PUT /config.
  ports: (refresh: boolean) => request<PortsReport>(refresh ? '/ports?refresh=1' : '/ports'),
  distros: () => request<Distro[]>('/distros')
}
