import { get, post, put } from '@/utils/request'

export type PluginInstanceState = 'installed' | 'starting' | 'running' | 'degraded' | 'stopped'

export interface PluginCatalog {
  plugin_id: string
  revision: number
  name: string
  version: string
  kind: string
  connector_type: string
  image: string
  image_digest: string
  manifest_digest: string
  manifest: Record<string, unknown>
  config_schema: Record<string, unknown>
  created_by?: string
  created_at: string
}

export interface PluginInstance {
  id: string
  tenant_id: number
  plugin_id: string
  name: string
  catalog_revision: number
  active_digest: string
  previous_catalog_revision?: number
  previous_digest?: string
  state: PluginInstanceState
  generation: number
  observed_generation: number
  status_message: string
  last_health_at?: string
  started_at?: string
  stopped_at?: string
  created_at: string
  updated_at: string
}

export interface PluginEvent {
  id: number
  instance_id: string
  plugin_id: string
  catalog_revision: number
  image_digest: string
  type: string
  outcome: 'success' | 'failed' | 'denied'
  actor_user_id?: string
  message: string
  details: Record<string, unknown>
  created_at: string
}

export interface PluginOverview {
  enabled: boolean
  catalogs: PluginCatalog[]
  instances: PluginInstance[]
}

export interface InstallPluginPayload {
  manifest_yaml: string
  config_schema: Record<string, unknown>
  tenant_id?: number
  instance_name?: string
  instance_config?: Record<string, unknown>
}

export interface PluginHealth {
  instance_id: string
  state: string
  message: string
  checked_at: string
  runtime: {
    running: boolean
    oom_killed: boolean
    exit_code: number
    network_mode: string
  }
  metrics?: Record<string, number>
}

const tenantQuery = (tenantId: number) => `tenant_id=${encodeURIComponent(String(tenantId))}`

export function listPlugins(tenantId?: number): Promise<PluginOverview> {
  return get(`/api/v1/system/admin/plugins${tenantId ? `?${tenantQuery(tenantId)}` : ''}`) as unknown as Promise<PluginOverview>
}

export function installPlugin(payload: InstallPluginPayload): Promise<{ catalog: PluginCatalog; instance?: PluginInstance }> {
  return post('/api/v1/system/admin/plugins/install', payload) as unknown as Promise<{ catalog: PluginCatalog; instance?: PluginInstance }>
}

export function getPlugin(instanceId: string, tenantId: number): Promise<PluginInstance> {
  return get(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}?${tenantQuery(tenantId)}`) as unknown as Promise<PluginInstance>
}

export function updatePluginConfig(instanceId: string, tenantId: number, config: Record<string, unknown>): Promise<PluginInstance> {
  return put(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/config?${tenantQuery(tenantId)}`, { config }) as unknown as Promise<PluginInstance>
}

export function startPlugin(instanceId: string, tenantId: number): Promise<PluginInstance> {
  return post(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/start?${tenantQuery(tenantId)}`, {}) as unknown as Promise<PluginInstance>
}

export function stopPlugin(instanceId: string, tenantId: number, reason = ''): Promise<PluginInstance> {
  return post(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/stop?${tenantQuery(tenantId)}`, { reason }) as unknown as Promise<PluginInstance>
}

export function checkPluginHealth(instanceId: string, tenantId: number): Promise<PluginHealth> {
  return get(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/health?${tenantQuery(tenantId)}`) as unknown as Promise<PluginHealth>
}

export function upgradePlugin(instanceId: string, tenantId: number, revision: number): Promise<PluginInstance> {
  return post(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/upgrade?${tenantQuery(tenantId)}`, { revision }) as unknown as Promise<PluginInstance>
}

export function rollbackPlugin(instanceId: string, tenantId: number): Promise<PluginInstance> {
  return post(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/rollback?${tenantQuery(tenantId)}`, {}) as unknown as Promise<PluginInstance>
}

export function listPluginRevisions(pluginId: string): Promise<PluginCatalog[]> {
  return get(`/api/v1/system/admin/plugins/catalog/${encodeURIComponent(pluginId)}/revisions`) as unknown as Promise<PluginCatalog[]>
}

export function listPluginEvents(instanceId: string, tenantId: number, afterId = 0, limit = 50): Promise<{ events: PluginEvent[]; next_after_id: number }> {
  const query = new URLSearchParams({ tenant_id: String(tenantId), after_id: String(afterId), limit: String(limit) })
  return get(`/api/v1/system/admin/plugins/${encodeURIComponent(instanceId)}/events?${query}`) as unknown as Promise<{ events: PluginEvent[]; next_after_id: number }>
}
