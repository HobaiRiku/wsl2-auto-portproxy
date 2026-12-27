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
  error?: string
}
export interface Discovered {
  protocol: 'tcp' | 'udp'
  port: number
  decision: 'forwarded' | 'partial' | 'blocked' | 'ignored' | 'udp-disabled' | 'not-predefined' | 'conflict' | 'not-listening'
  local?: number[]
}
export interface MirroredPort {
  protocol: 'tcp' | 'udp'
  port: number
  addresses: { address: string; scope: string; family: string }[]
  verdict: string
  reasons: string[]
  owners: { pid: number; process?: string; addresses: string[]; confirmed: boolean }[]
}
export interface MirroredReport {
  ports: MirroredPort[]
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
  configured: { state: 'set' | 'unset' | 'missing' | 'ambiguous' | 'unreadable'; mode?: string; path?: string; issues: { code: string; lines: number[] }[]; error?: string }
  startedAt?: string
  windows: VersionValue
  wsl: VersionValue
  status: 'match' | 'mismatch' | 'not-running' | 'unknown'
  reason?: string
}
export interface Status {
  version: string
  startedAt: string
  configError?: string
  wsl: { state: string; distro: string; ip: string; networkMode: string; lastScan?: string; error?: string }
  discovered: Discovered[]
  proxies: ProxyStatus[]
  // Only present in mirrored mode after a successful scan.
  mirrored?: MirroredReport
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
  distros: () => request<Distro[]>('/distros')
}
