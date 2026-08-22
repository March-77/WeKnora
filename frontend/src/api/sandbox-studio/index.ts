import { del, get, getDown, patch, post, postUpload } from '@/utils/request'

export type SandboxBackendType = 'cube' | 'e2b' | 'docker' | 'local' | string

export interface SandboxBackendOption {
  id: string
  name: string
  type: SandboxBackendType
  available: boolean
  reason?: string
}

export interface SandboxResourceLimits {
  cpu_millis?: number
  memory_bytes?: number
  disk_bytes?: number
  cpu_time_millis?: number
  max_terminals?: number
  idle_timeout_seconds?: number
  max_execution_seconds?: number
}

export interface SandboxStudioCapabilities {
  session_id: string
  terminal: boolean
  files: boolean
  artifacts: boolean
  audit: boolean
  backends: SandboxBackendOption[]
  default_sandbox_config_id?: string
  limits?: SandboxResourceLimits
}

export interface SandboxTerminalTicket {
  ticket: string
  websocket_url: string
  terminal_id?: string
  expires_at?: string
}

export interface SandboxFileEntry {
  path: string
  name: string
  kind: 'file' | 'directory'
  size?: number
  mime_type?: string
  modified_at?: string
  revision?: string | number
}

export type SandboxArtifactKind = 'pptx' | 'xlsx' | 'html' | 'file' | string

export interface SandboxArtifactManifest {
  id: string
  kind: SandboxArtifactKind
  mime_type?: string
  title: string
  entrypoint: string
  size?: number
  preview_status?: 'ready' | 'pending' | 'failed' | 'unsupported' | string
  thumbnail_url?: string
  thumbnail_entrypoint?: string
  created_at?: string
}

export interface SandboxAuditEntry {
  id: string | number
  action: string
  outcome: 'success' | 'failed' | 'denied' | 'partial' | 'canceled' | string
  command?: string
  actor_user_id?: string
  terminal_id?: string
  target_path?: string
  exit_code?: number
  duration_ms?: number
  details?: Record<string, unknown> | string | null
  created_at: string
}

export interface SandboxAuditPage {
  items: SandboxAuditEntry[]
  next_cursor?: string | number
}

interface ApiEnvelope<T> {
  success?: boolean
  data?: T
  message?: string
  next_cursor?: string | number
}

const sessionRoot = (sessionId: string) =>
  `/api/v1/sandbox-studio/sessions/${encodeURIComponent(sessionId)}`

function unwrap<T>(response: T | ApiEnvelope<T>): T {
  if (response && typeof response === 'object' && 'success' in response) {
    const envelope = response as ApiEnvelope<T>
    if (envelope.success === false) throw new Error(envelope.message || 'Sandbox Studio request failed')
    return envelope.data as T
  }
  return response as T
}

function asBoolean(value: unknown, fallback = true): boolean {
  return typeof value === 'boolean' ? value : fallback
}

function normalizeBackend(raw: any): SandboxBackendOption | null {
  if (!raw || typeof raw !== 'object') return null
  const id = String(raw.sandbox_config_id || raw.config_id || raw.id || '')
  if (!id) return null
  const type = String(raw.backend_type || raw.type || raw.backend || 'unknown')
  return {
    id,
    name: String(raw.name || raw.display_name || type),
    type,
    available: raw.available !== false && raw.status !== 'disabled' && raw.status !== 'unavailable',
    reason: raw.reason ? String(raw.reason) : undefined,
  }
}

export async function getSandboxStudioCapabilities(
  sessionId: string,
  sandboxConfigId?: string,
): Promise<SandboxStudioCapabilities> {
  const query = sandboxConfigId
    ? `?${new URLSearchParams({ sandbox_config_id: sandboxConfigId }).toString()}`
    : ''
  const raw: any = unwrap(await get(`${sessionRoot(sessionId)}/capabilities${query}`)) || {}
  const rawBackends = Array.isArray(raw.backends)
    ? raw.backends
    : Array.isArray(raw.sandbox_configs)
      ? raw.sandbox_configs
      : []
  return {
    session_id: String(raw.session_id || sessionId),
    terminal: asBoolean(raw.terminal ?? raw.terminal_capable),
    files: asBoolean(raw.files ?? raw.file_capable),
    artifacts: asBoolean(raw.artifacts ?? raw.artifact_capable),
    audit: asBoolean(raw.audit ?? raw.audit_capable),
    backends: rawBackends.map(normalizeBackend).filter(Boolean) as SandboxBackendOption[],
    default_sandbox_config_id: raw.default_sandbox_config_id || raw.default_config_id || undefined,
    limits: raw.limits || raw.resource_limits || undefined,
  }
}

export async function createSandboxTerminalTicket(
  sessionId: string,
  body: { sandbox_config_id?: string; terminal_id?: string },
): Promise<SandboxTerminalTicket> {
  const value: any = unwrap(await post(`${sessionRoot(sessionId)}/tickets`, body)) || {}
  if (!value.ticket || !value.websocket_url) {
    throw new Error('Sandbox ticket response is missing ticket or websocket_url')
  }
  return {
    ticket: String(value.ticket),
    websocket_url: String(value.websocket_url),
    terminal_id: value.terminal_id ? String(value.terminal_id) : undefined,
    expires_at: value.expires_at ? String(value.expires_at) : undefined,
  }
}

function normalizeFile(raw: any): SandboxFileEntry | null {
  if (!raw || typeof raw !== 'object') return null
  const path = String(raw.path || raw.relative_path || '')
  if (!path) return null
  const pieces = path.replace(/\/+$/, '').split('/')
  const rawKind = String(raw.kind || raw.type || '').toLowerCase()
  return {
    path,
    name: String(raw.name || pieces[pieces.length - 1] || path),
    kind: raw.is_dir === true || rawKind === 'directory' || rawKind === 'dir' ? 'directory' : 'file',
    size: Number.isFinite(Number(raw.size)) ? Number(raw.size) : undefined,
    mime_type: raw.mime_type || raw.mime || undefined,
    modified_at: raw.modified_at || raw.updated_at || undefined,
    revision: raw.revision,
  }
}

export async function listSandboxFiles(sessionId: string): Promise<SandboxFileEntry[]> {
  const value: any = unwrap(await get(`${sessionRoot(sessionId)}/files`))
  const rows = Array.isArray(value) ? value : value?.files || value?.items || []
  return rows.map(normalizeFile).filter(Boolean) as SandboxFileEntry[]
}

export function getSandboxFileContent(sessionId: string, path: string): Promise<Blob> {
  const query = new URLSearchParams({ path })
  return getDown(`${sessionRoot(sessionId)}/files/content?${query.toString()}`)
}

export async function uploadSandboxFile(
  sessionId: string,
  file: File,
  directory = '',
  onProgress?: (percent: number) => void,
): Promise<void> {
  const body = new FormData()
  body.append('file', file, file.name)
  if (directory) body.append('path', directory)
  const response: any = await postUpload(
    `${sessionRoot(sessionId)}/files/upload`,
    body,
    (event: { loaded?: number; total?: number }) => {
      if (!onProgress || !event.total) return
      onProgress(Math.min(100, Math.round(((event.loaded || 0) / event.total) * 100)))
    },
  )
  unwrap(response)
}

export async function createSandboxDirectory(sessionId: string, path: string): Promise<void> {
  unwrap(await post(`${sessionRoot(sessionId)}/directories`, { path }))
}

export async function moveSandboxFile(sessionId: string, path: string, newPath: string): Promise<void> {
  unwrap(await patch(`${sessionRoot(sessionId)}/files`, { path, new_path: newPath }))
}

export async function deleteSandboxFile(sessionId: string, path: string): Promise<void> {
  const query = new URLSearchParams({ path })
  unwrap(await del(`${sessionRoot(sessionId)}/files?${query.toString()}`))
}

function normalizeArtifact(raw: any, index: number): SandboxArtifactManifest | null {
  if (!raw || typeof raw !== 'object') return null
  const entrypoint = String(raw.entrypoint || raw.path || raw.source_path || '')
  const kind = String(raw.kind || raw.type || 'file').toLowerCase()
  if (!entrypoint) return null
  return {
    id: String(raw.id || raw.artifact_id || `${entrypoint}:${index}`),
    kind,
    mime_type: raw.mime_type || raw.mime || undefined,
    title: String(raw.title || raw.name || entrypoint.split('/').pop() || entrypoint),
    entrypoint,
    size: Number.isFinite(Number(raw.size)) ? Number(raw.size) : undefined,
    preview_status: raw.preview_status || raw.status || 'ready',
    thumbnail_url: raw.thumbnail_url || undefined,
    thumbnail_entrypoint: raw.thumbnail_entrypoint || raw.preview?.thumbnail_entrypoint || undefined,
    created_at: raw.created_at || undefined,
  }
}

export async function listSandboxArtifacts(sessionId: string): Promise<SandboxArtifactManifest[]> {
  const value: any = unwrap(await get(`${sessionRoot(sessionId)}/artifacts`))
  const rows = Array.isArray(value) ? value : value?.artifacts || value?.items || []
  return rows.map(normalizeArtifact).filter(Boolean) as SandboxArtifactManifest[]
}

export async function listSandboxAudit(
  sessionId: string,
  cursor?: string | number,
): Promise<SandboxAuditPage> {
  const query = new URLSearchParams()
  if (cursor !== undefined && cursor !== '') query.set('cursor', String(cursor))
  const response: any = await get(`${sessionRoot(sessionId)}/audit${query.size ? `?${query}` : ''}`)
  const envelope = response as ApiEnvelope<any>
  const value: any = unwrap(response) || {}
  const rows = Array.isArray(value) ? value : value.items || value.audit || value.entries || []
  return {
    items: rows.map((row: any, index: number) => ({
      ...row,
      id: row.id ?? `${row.created_at || 'audit'}:${index}`,
      action: String(row.action || row.type || 'sandbox.unknown'),
      outcome: String(row.outcome || row.status || 'success'),
      created_at: String(row.created_at || row.timestamp || new Date().toISOString()),
    })),
    next_cursor: value.next_cursor ?? envelope.next_cursor,
  }
}
