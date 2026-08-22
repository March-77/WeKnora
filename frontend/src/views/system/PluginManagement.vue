<template>
  <div class="plugin-management">
    <header class="section-header plugin-header">
      <div>
        <h2>{{ t('knoraPlug.title') }}</h2>
        <p class="section-description">{{ t('knoraPlug.description') }}</p>
      </div>
      <div class="plugin-header__actions">
        <t-button variant="outline" :loading="loading" @click="load">
          <template #icon><t-icon name="refresh" /></template>
          {{ t('knoraPlug.refresh') }}
        </t-button>
        <t-button theme="primary" :disabled="!enabled" @click="installVisible = true">
          <template #icon><t-icon name="add" /></template>
          {{ t('knoraPlug.install') }}
        </t-button>
      </div>
    </header>

    <div v-if="loaded && !enabled" class="plugin-state plugin-state--warning" role="alert">
      <t-icon name="info-circle" size="22px" />
      <div>
        <strong>{{ t('knoraPlug.disabledTitle') }}</strong>
        <p>{{ t('knoraPlug.disabledDescription') }}</p>
      </div>
    </div>

    <div v-if="error" class="plugin-state plugin-state--error" role="alert">
      <t-icon name="error-circle" size="22px" />
      <div><strong>{{ t('knoraPlug.loadFailed') }}</strong><p>{{ error }}</p></div>
    </div>

    <div v-if="loading && !loaded" class="plugin-loading">
      <t-skeleton animation="gradient" :row-col="[{ width: '35%' }, { width: '100%', height: '48px' }, { width: '100%', height: '48px' }]" />
    </div>

    <template v-else>
      <section class="plugin-summary">
        <div class="plugin-metric">
          <span>{{ t('knoraPlug.catalogCount') }}</span><strong>{{ catalogs.length }}</strong>
        </div>
        <div class="plugin-metric">
          <span>{{ t('knoraPlug.instanceCount') }}</span><strong>{{ instances.length }}</strong>
        </div>
        <div class="plugin-metric plugin-metric--healthy">
          <span>{{ t('knoraPlug.runningCount') }}</span><strong>{{ runningCount }}</strong>
        </div>
        <div class="plugin-metric" :class="{ 'plugin-metric--danger': degradedCount > 0 }">
          <span>{{ t('knoraPlug.degradedCount') }}</span><strong>{{ degradedCount }}</strong>
        </div>
      </section>

      <section class="plugin-panel">
        <div class="plugin-panel__heading">
          <div><h3>{{ t('knoraPlug.instancesTitle') }}</h3><p>{{ t('knoraPlug.instancesDescription') }}</p></div>
          <t-tag variant="light">{{ t('knoraPlug.tenantScope', { id: tenantId || '-' }) }}</t-tag>
        </div>
        <div v-if="instances.length === 0" class="plugin-empty">
          <t-icon name="extension" size="30px" />
          <span>{{ t('knoraPlug.empty') }}</span>
        </div>
        <t-table v-else row-key="id" :data="instances" :columns="columns" hover size="medium">
          <template #plugin="{ row }">
            <div class="plugin-name-cell">
              <strong>{{ row.name }}</strong>
              <span>{{ row.plugin_id }} · {{ catalogName(row) }}</span>
            </div>
          </template>
          <template #revision="{ row }">
            <div class="plugin-revision-cell">
              <span>r{{ row.catalog_revision }} · {{ catalogVersion(row) }}</span>
              <code :title="row.active_digest">{{ shortDigest(row.active_digest) }}</code>
            </div>
          </template>
          <template #state="{ row }">
            <t-tag :theme="stateTheme(row.state)" variant="light">{{ t(`knoraPlug.states.${row.state}`) }}</t-tag>
            <div v-if="row.generation !== row.observed_generation" class="plugin-pending">
              {{ t('knoraPlug.generationPending', { desired: row.generation, observed: row.observed_generation }) }}
            </div>
          </template>
          <template #health="{ row }">
            <div class="plugin-health-cell">
              <span>{{ row.last_health_at ? formatTime(row.last_health_at) : '—' }}</span>
              <small :title="row.status_message">{{ row.status_message || '—' }}</small>
            </div>
          </template>
          <template #actions="{ row }">
            <div class="plugin-actions">
              <t-button v-if="row.state !== 'running'" size="small" variant="text" :loading="isBusy(row.id, 'start')" :disabled="!enabled" @click="start(row)">
                {{ t('knoraPlug.actions.start') }}
              </t-button>
              <t-button v-else size="small" variant="text" theme="warning" :loading="isBusy(row.id, 'stop')" @click="confirmStop(row)">
                {{ t('knoraPlug.actions.stop') }}
              </t-button>
              <t-button size="small" variant="text" :loading="isBusy(row.id, 'health')" :disabled="row.state !== 'running'" @click="health(row)">
                {{ t('knoraPlug.actions.health') }}
              </t-button>
              <t-dropdown :options="actionOptions(row)" @click="(option: any) => onMoreAction(row, option.value)">
                <t-button size="small" variant="text"><t-icon name="more" /></t-button>
              </t-dropdown>
            </div>
          </template>
        </t-table>
      </section>

      <section class="plugin-panel">
        <div class="plugin-panel__heading">
          <div><h3>{{ t('knoraPlug.catalogTitle') }}</h3><p>{{ t('knoraPlug.catalogDescription') }}</p></div>
        </div>
        <div class="plugin-catalog-grid">
          <article v-for="catalog in catalogs" :key="catalog.plugin_id" class="plugin-catalog-card">
            <div class="plugin-catalog-card__top">
              <div><strong>{{ catalog.name }}</strong><span>{{ catalog.plugin_id }}</span></div>
              <t-tag variant="light">v{{ catalog.version }} · r{{ catalog.revision }}</t-tag>
            </div>
            <dl>
              <div><dt>{{ t('knoraPlug.connector') }}</dt><dd>{{ catalog.connector_type }}</dd></div>
              <div><dt>{{ t('knoraPlug.imageDigest') }}</dt><dd><code :title="catalog.image_digest">{{ shortDigest(catalog.image_digest) }}</code></dd></div>
            </dl>
          </article>
        </div>
      </section>
    </template>

    <t-dialog v-model:visible="installVisible" :header="t('knoraPlug.installTitle')" width="720px" :confirm-btn="{ content: t('knoraPlug.install'), loading: installing }" @confirm="submitInstall">
      <div class="plugin-form">
        <t-alert theme="warning" :message="t('knoraPlug.installWarning')" />
        <label><span>{{ t('knoraPlug.manifestLabel') }}</span><t-textarea v-model="installForm.manifest" :autosize="{ minRows: 9, maxRows: 15 }" /></label>
        <label><span>{{ t('knoraPlug.schemaLabel') }}</span><t-textarea v-model="installForm.schema" :autosize="{ minRows: 5, maxRows: 10 }" /></label>
        <div class="plugin-form__row">
          <label><span>{{ t('knoraPlug.instanceName') }}</span><t-input v-model="installForm.instanceName" :placeholder="t('knoraPlug.instanceNamePlaceholder')" /></label>
          <label><span>{{ t('knoraPlug.tenantId') }}</span><t-input :value="String(tenantId || '')" disabled /></label>
        </div>
        <label><span>{{ t('knoraPlug.instanceConfig') }}</span><t-textarea v-model="installForm.config" :autosize="{ minRows: 3, maxRows: 7 }" /></label>
      </div>
    </t-dialog>

    <t-dialog v-model:visible="eventsVisible" :header="t('knoraPlug.eventsTitle')" width="760px" :footer="false">
      <div v-if="eventsLoading" class="plugin-loading"><t-loading /></div>
      <div v-else-if="events.length === 0" class="plugin-empty">{{ t('knoraPlug.noEvents') }}</div>
      <ol v-else class="plugin-events">
        <li v-for="event in events" :key="event.id">
          <span class="plugin-events__dot" :class="`plugin-events__dot--${event.outcome}`" />
          <div><strong>{{ event.type }}</strong><p>{{ event.message || '—' }}</p><small>{{ formatTime(event.created_at) }} · r{{ event.catalog_revision }}</small></div>
        </li>
      </ol>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { DialogPlugin, MessagePlugin, type TableProps } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import {
  checkPluginHealth,
  installPlugin,
  listPluginEvents,
  listPluginRevisions,
  listPlugins,
  rollbackPlugin,
  startPlugin,
  stopPlugin,
  upgradePlugin,
  type PluginCatalog,
  type PluginEvent,
  type PluginInstance,
  type PluginInstanceState,
} from '@/api/plugin'

const { t, locale } = useI18n()
const authStore = useAuthStore()
const tenantId = computed(() => Number(authStore.currentTenantId) || 0)
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const enabled = ref(false)
const catalogs = ref<PluginCatalog[]>([])
const instances = ref<PluginInstance[]>([])
const busy = ref('')
const installVisible = ref(false)
const installing = ref(false)
const eventsVisible = ref(false)
const eventsLoading = ref(false)
const events = ref<PluginEvent[]>([])
const installForm = reactive({ manifest: '', schema: '{\n  "type": "object"\n}', instanceName: '', config: '{}' })

const runningCount = computed(() => instances.value.filter((item) => item.state === 'running').length)
const degradedCount = computed(() => instances.value.filter((item) => item.state === 'degraded').length)
const catalogMap = computed(() => new Map(catalogs.value.map((item) => [item.plugin_id, item])))

const columns: TableProps['columns'] = [
  { colKey: 'plugin', title: t('knoraPlug.columns.plugin'), width: 210 },
  { colKey: 'revision', title: t('knoraPlug.columns.revision'), width: 150 },
  { colKey: 'state', title: t('knoraPlug.columns.state'), width: 140 },
  { colKey: 'health', title: t('knoraPlug.columns.health'), ellipsis: true },
  { colKey: 'actions', title: t('knoraPlug.columns.actions'), width: 245, fixed: 'right' },
]

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    const response = await listPlugins(tenantId.value || undefined)
    enabled.value = response.enabled
    catalogs.value = response.catalogs || []
    instances.value = response.instances || []
  } catch (cause: any) {
    error.value = cause?.message || t('knoraPlug.loadFailed')
  } finally {
    loading.value = false
    loaded.value = true
  }
}

const withAction = async (instance: PluginInstance, action: string, operation: () => Promise<unknown>) => {
  busy.value = `${instance.id}:${action}`
  try {
    await operation()
    MessagePlugin.success(t('knoraPlug.actionSuccess'))
    await load()
  } catch (cause: any) {
    MessagePlugin.error(cause?.message || t('knoraPlug.actionFailed'))
  } finally {
    busy.value = ''
  }
}

const isBusy = (id: string, action: string) => busy.value === `${id}:${action}`
const start = (instance: PluginInstance) => withAction(instance, 'start', () => startPlugin(instance.id, tenantId.value))
const health = async (instance: PluginInstance) => {
  busy.value = `${instance.id}:health`
  try {
    const result = await checkPluginHealth(instance.id, tenantId.value)
    MessagePlugin.success(t('knoraPlug.healthResult', { state: result.state, network: result.runtime.network_mode }))
    await load()
  } catch (cause: any) {
    MessagePlugin.error(cause?.message || t('knoraPlug.actionFailed'))
    await load()
  } finally { busy.value = '' }
}

const confirmStop = (instance: PluginInstance) => {
  const dialog = DialogPlugin.confirm({
    header: t('knoraPlug.stopTitle'), body: t('knoraPlug.stopConfirm', { name: instance.name }), theme: 'warning',
    onConfirm: async () => { dialog.destroy(); await withAction(instance, 'stop', () => stopPlugin(instance.id, tenantId.value, 'stopped by SystemAdmin')) },
    onCancel: () => dialog.destroy(),
  })
}

const actionOptions = (instance: PluginInstance) => [
  { content: t('knoraPlug.actions.upgrade'), value: 'upgrade' },
  { content: t('knoraPlug.actions.rollback'), value: 'rollback', disabled: !instance.previous_catalog_revision },
  { content: t('knoraPlug.actions.events'), value: 'events' },
]

const onMoreAction = async (instance: PluginInstance, action: string) => {
  if (action === 'events') { await openEvents(instance); return }
  if (action === 'rollback') {
    const dialog = DialogPlugin.confirm({
      header: t('knoraPlug.rollbackTitle'), body: t('knoraPlug.rollbackConfirm', { revision: instance.previous_catalog_revision }), theme: 'warning',
      onConfirm: async () => { dialog.destroy(); await withAction(instance, 'rollback', () => rollbackPlugin(instance.id, tenantId.value)) },
      onCancel: () => dialog.destroy(),
    })
    return
  }
  if (action === 'upgrade') {
    try {
      const revisions = await listPluginRevisions(instance.plugin_id)
      const target = revisions.find((item) => item.revision > instance.catalog_revision)
      if (!target) { MessagePlugin.info(t('knoraPlug.noUpgrade')); return }
      const dialog = DialogPlugin.confirm({
        header: t('knoraPlug.upgradeTitle'), body: t('knoraPlug.upgradeConfirm', { version: target.version, revision: target.revision }), theme: 'warning',
        onConfirm: async () => { dialog.destroy(); await withAction(instance, 'upgrade', () => upgradePlugin(instance.id, tenantId.value, target.revision)) },
        onCancel: () => dialog.destroy(),
      })
    } catch (cause: any) { MessagePlugin.error(cause?.message || t('knoraPlug.actionFailed')) }
  }
}

const openEvents = async (instance: PluginInstance) => {
  eventsVisible.value = true
  eventsLoading.value = true
  events.value = []
  try {
    const response = await listPluginEvents(instance.id, tenantId.value)
    events.value = response.events || []
  } catch (cause: any) { MessagePlugin.error(cause?.message || t('knoraPlug.actionFailed')) }
  finally { eventsLoading.value = false }
}

const submitInstall = async () => {
  if (!installForm.manifest.trim()) { MessagePlugin.warning(t('knoraPlug.manifestRequired')); return }
  installing.value = true
  try {
    const schema = JSON.parse(installForm.schema)
    const config = JSON.parse(installForm.config || '{}')
    await installPlugin({
      manifest_yaml: installForm.manifest, config_schema: schema,
      tenant_id: installForm.instanceName.trim() ? tenantId.value : undefined,
      instance_name: installForm.instanceName.trim() || undefined,
      instance_config: config,
    })
    installVisible.value = false
    MessagePlugin.success(t('knoraPlug.installSuccess'))
    await load()
  } catch (cause: any) { MessagePlugin.error(cause?.message || t('knoraPlug.installFailed')) }
  finally { installing.value = false }
}

const stateTheme = (state: PluginInstanceState) => ({ running: 'success', degraded: 'danger', starting: 'warning', stopped: 'default', installed: 'primary' }[state] || 'default') as any
const catalogName = (instance: PluginInstance) => catalogMap.value.get(instance.plugin_id)?.name || instance.plugin_id
const catalogVersion = (instance: PluginInstance) => catalogMap.value.get(instance.plugin_id)?.version || '—'
const shortDigest = (digest: string) => digest ? `${digest.slice(0, 14)}…${digest.slice(-8)}` : '—'
const formatTime = (value: string) => new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'medium' }).format(new Date(value))

onMounted(load)
</script>

<style scoped lang="less">
.plugin-management { display: flex; flex-direction: column; gap: 18px; }
.plugin-header { display: flex; justify-content: space-between; gap: 20px; align-items: flex-start; }
.plugin-header__actions, .plugin-actions { display: flex; gap: 8px; align-items: center; }
.plugin-state { display: flex; gap: 12px; padding: 14px 16px; border: 1px solid var(--td-component-stroke); border-radius: 8px; background: var(--td-bg-color-secondarycontainer); p { margin: 4px 0 0; color: var(--td-text-color-secondary); } }
.plugin-state--warning { border-color: var(--td-warning-color-4); background: var(--td-warning-color-1); }
.plugin-state--error { border-color: var(--td-error-color-4); background: var(--td-error-color-1); }
.plugin-loading { padding: 28px 8px; }
.plugin-summary { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; }
.plugin-metric { border: 1px solid var(--td-component-stroke); border-radius: 8px; padding: 14px 16px; display: flex; justify-content: space-between; align-items: baseline; span { color: var(--td-text-color-secondary); } strong { font-size: 24px; } }
.plugin-metric--healthy strong { color: var(--td-success-color); } .plugin-metric--danger strong { color: var(--td-error-color); }
.plugin-panel { border: 1px solid var(--td-component-stroke); border-radius: 10px; overflow: hidden; }
.plugin-panel__heading { display: flex; align-items: flex-start; justify-content: space-between; padding: 16px 18px; border-bottom: 1px solid var(--td-component-stroke); h3, p { margin: 0; } p { margin-top: 5px; color: var(--td-text-color-secondary); } }
.plugin-empty { min-height: 110px; display: flex; align-items: center; justify-content: center; flex-direction: column; gap: 8px; color: var(--td-text-color-secondary); }
.plugin-name-cell, .plugin-revision-cell, .plugin-health-cell { display: flex; flex-direction: column; gap: 3px; min-width: 0; span, small { color: var(--td-text-color-secondary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } }
code { font-family: var(--td-font-family-mono, monospace); font-size: 11px; }
.plugin-pending { margin-top: 4px; font-size: 11px; color: var(--td-warning-color); }
.plugin-catalog-grid { padding: 16px; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.plugin-catalog-card { padding: 14px; border: 1px solid var(--td-component-stroke); border-radius: 8px; }
.plugin-catalog-card__top { display: flex; justify-content: space-between; gap: 10px; > div { display: flex; flex-direction: column; gap: 3px; min-width: 0; } span { color: var(--td-text-color-secondary); } }
.plugin-catalog-card dl { margin: 12px 0 0; display: grid; gap: 6px; div { display: flex; justify-content: space-between; gap: 12px; } dt { color: var(--td-text-color-secondary); } dd { margin: 0; } }
.plugin-form { display: flex; flex-direction: column; gap: 14px; label { display: flex; flex-direction: column; gap: 6px; font-weight: 500; } }
.plugin-form__row { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.plugin-events { list-style: none; padding: 4px 0; margin: 0; display: flex; flex-direction: column; gap: 14px; li { display: grid; grid-template-columns: 12px 1fr; gap: 10px; } p { margin: 3px 0; color: var(--td-text-color-secondary); } small { color: var(--td-text-color-placeholder); } }
.plugin-events__dot { margin-top: 5px; width: 9px; height: 9px; border-radius: 50%; background: var(--td-brand-color); } .plugin-events__dot--failed, .plugin-events__dot--denied { background: var(--td-error-color); }
@media (max-width: 900px) { .plugin-summary { grid-template-columns: repeat(2, 1fr); } .plugin-catalog-grid { grid-template-columns: 1fr; } }
</style>
