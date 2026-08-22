<template>
  <div class="sandbox-studio">
    <header class="sandbox-studio__header">
      <div class="sandbox-studio__heading">
        <div class="sandbox-studio__logo"><t-icon name="terminal-rectangle" /></div>
        <div>
          <h1>{{ t('sandboxStudio.title') }}</h1>
          <p v-if="sessionId">
            {{ t('sandboxStudio.session') }}
            <code :title="sessionId">{{ shortSessionId }}</code>
          </p>
          <p v-else>{{ t('sandboxStudio.description') }}</p>
        </div>
      </div>

      <div v-if="sessionId" class="sandbox-studio__header-controls">
        <div v-if="selectedBackend" class="sandbox-studio__backend-mark">
          <SandboxBackendBadge :type="selectedBackend.type" size="sm" />
        </div>
        <t-select
          v-if="backendOptions.length"
          :value="selectedSandboxConfigId"
          class="sandbox-studio__backend-select"
          size="small"
          :options="backendOptions"
          :placeholder="t('sandboxStudio.backend.select')"
          @change="switchBackend(String($event))"
        />
        <t-tag v-if="capabilities?.limits?.max_terminals" size="small" variant="light-outline">
          {{ t('sandboxStudio.limits.terminals', { count: capabilities.limits.max_terminals }) }}
        </t-tag>
        <t-tag v-if="capabilities?.limits?.memory_bytes" size="small" variant="light-outline">
          {{ formatBytes(capabilities.limits.memory_bytes) }} RAM
        </t-tag>
        <div class="sandbox-studio__panel-toggles">
          <t-button size="small" variant="text" shape="square" :class="{ 'is-active': leftVisible }" :title="t('sandboxStudio.files.title')" @click="leftVisible = !leftVisible">
            <template #icon><t-icon name="folder" /></template>
          </t-button>
          <t-button size="small" variant="text" shape="square" :class="{ 'is-active': rightVisible }" :title="t('sandboxStudio.preview.title')" @click="rightVisible = !rightVisible">
            <template #icon><t-icon name="view-module" /></template>
          </t-button>
        </div>
      </div>
    </header>

    <main v-if="!sessionId" class="sandbox-studio__landing">
      <div class="sandbox-studio__landing-card">
        <span class="sandbox-studio__landing-icon"><t-icon name="terminal-rectangle" /></span>
        <h2>{{ t('sandboxStudio.landing.title') }}</h2>
        <p>{{ t('sandboxStudio.landing.description') }}</p>
        <form @submit.prevent="openSession">
          <t-input v-model="sessionInput" :placeholder="t('sandboxStudio.landing.placeholder')" clearable />
          <t-button theme="primary" type="submit" :disabled="!sessionInput.trim()">
            {{ t('sandboxStudio.landing.open') }}
          </t-button>
        </form>
        <span>{{ t('sandboxStudio.landing.hint') }}</span>
      </div>
    </main>

    <main v-else-if="booting" class="sandbox-studio__page-state">
      <t-loading size="medium" />
      <span>{{ t('sandboxStudio.connecting') }}</span>
    </main>

    <main v-else-if="bootError" class="sandbox-studio__page-state is-error">
      <t-icon name="error-circle" size="42px" />
      <h2>{{ t('sandboxStudio.unavailable') }}</h2>
      <p>{{ bootError }}</p>
      <t-button theme="primary" @click="loadWorkspace">{{ t('sandboxStudio.retry') }}</t-button>
    </main>

    <main
      v-else
      ref="workspaceElement"
      class="sandbox-studio__workspace"
      :class="{ 'is-resizing': resizingPane }"
      :style="workspaceStyle"
    >
      <aside class="sandbox-studio__left-pane" :aria-hidden="!leftVisible">
        <SandboxFileTree
          :entries="files"
          :selected-path="previewSelection?.path"
          :loading="filesLoading"
          :uploading="uploading"
          :disabled="capabilities?.files === false"
          @refresh="loadFiles"
          @select="selectFile"
          @upload="uploadFiles"
          @create-directory="createDirectory"
          @move="moveFile"
          @delete="deleteFile"
        />
      </aside>

      <div
        class="sandbox-studio__resizer is-left"
        :class="{ 'is-hidden': !leftVisible }"
        role="separator"
        aria-orientation="vertical"
        @pointerdown="startResize('left', $event)"
      />

      <section class="sandbox-studio__terminal-pane">
        <header class="sandbox-studio__terminal-tabs">
          <div class="sandbox-studio__terminal-tab-list" role="tablist">
            <button
              v-for="tab in terminalTabs"
              :key="tab.key"
              type="button"
              role="tab"
              :aria-selected="tab.key === activeTerminalKey"
              :class="{ 'is-active': tab.key === activeTerminalKey }"
              @click="activeTerminalKey = tab.key"
            >
              <span class="sandbox-studio__tab-dot" :class="`is-${tab.state.phase}`" />
              {{ t('sandboxStudio.terminal.tab', { number: tab.number }) }}
              <t-icon
                v-if="terminalTabs.length > 1"
                name="close"
                class="sandbox-studio__tab-close"
                @click.stop="closeTerminal(tab.key)"
              />
            </button>
          </div>
          <t-tooltip :content="t('sandboxStudio.terminal.add')">
            <t-button size="small" variant="text" shape="square" :disabled="terminalTabs.length >= maxTerminals" @click="addTerminal">
              <template #icon><t-icon name="add" /></template>
            </t-button>
          </t-tooltip>
        </header>

        <SandboxTerminal
          v-for="tab in terminalTabs"
          v-show="tab.key === activeTerminalKey"
          :key="tab.key"
          :ref="(value) => setTerminalRef(tab.key, value)"
          :session-id="sessionId"
          :sandbox-config-id="selectedSandboxConfigId || undefined"
          @state-change="updateTerminalState(tab.key, $event)"
          @activity="onTerminalActivity"
        />
      </section>

      <div
        class="sandbox-studio__resizer is-right"
        :class="{ 'is-hidden': !rightVisible }"
        role="separator"
        aria-orientation="vertical"
        @pointerdown="startResize('right', $event)"
      />

      <aside class="sandbox-studio__right-pane" :aria-hidden="!rightVisible">
        <div class="sandbox-studio__right-tabs" role="tablist">
          <button type="button" :class="{ 'is-active': rightTab === 'preview' }" @click="rightTab = 'preview'">
            <t-icon name="browse" />{{ t('sandboxStudio.preview.title') }}
            <span v-if="artifacts.length" class="sandbox-studio__count">{{ artifacts.length }}</span>
          </button>
          <button type="button" :class="{ 'is-active': rightTab === 'audit' }" @click="rightTab = 'audit'">
            <t-icon name="file-paste" />{{ t('sandboxStudio.audit.title') }}
            <span v-if="auditEntries.length" class="sandbox-studio__count">{{ auditEntries.length }}</span>
          </button>
        </div>

        <template v-if="rightTab === 'preview'">
          <div v-if="artifacts.length" class="sandbox-studio__artifacts">
            <button
              v-for="artifact in artifacts"
              :key="artifact.id"
              type="button"
              :class="{ 'is-active': previewSelection?.path === artifact.entrypoint }"
              :title="artifact.entrypoint"
              @click="selectArtifact(artifact)"
            >
              <t-icon :name="artifactIcon(artifact.kind)" />
              <span>{{ artifact.title }}</span>
              <i :class="`is-${artifact.preview_status || 'ready'}`" />
            </button>
          </div>
          <SandboxArtifactPreview
            ref="previewComponent"
            :session-id="sessionId"
            :selection="previewSelection"
          />
        </template>
        <SandboxAuditLog
          v-else
          :entries="auditEntries"
          :loading="auditLoading"
          :has-more="auditCursor !== undefined"
          @refresh="loadAudit(true)"
          @load-more="loadAudit(false)"
        />
      </aside>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createSandboxDirectory,
  deleteSandboxFile,
  getSandboxStudioCapabilities,
  listSandboxArtifacts,
  listSandboxAudit,
  listSandboxFiles,
  moveSandboxFile,
  uploadSandboxFile,
  type SandboxArtifactManifest,
  type SandboxAuditEntry,
  type SandboxBackendOption,
  type SandboxFileEntry,
  type SandboxStudioCapabilities,
} from '@/api/sandbox-studio'
import type { SandboxServerFrame, SandboxTerminalState } from '@/features/sandbox-studio/protocol'
import SandboxBackendBadge from '@/components/settings/SandboxBackendBadge.vue'
import SandboxFileTree from '@/components/sandbox-studio/SandboxFileTree.vue'
import SandboxTerminal from '@/components/sandbox-studio/SandboxTerminal.vue'
import SandboxArtifactPreview, { type SandboxPreviewSelection } from '@/components/sandbox-studio/SandboxArtifactPreview.vue'
import SandboxAuditLog from '@/components/sandbox-studio/SandboxAuditLog.vue'

interface TerminalTab {
  key: string
  number: number
  state: SandboxTerminalState
}

type ResizePane = '' | 'left' | 'right'

const LEFT_WIDTH_KEY = 'sandbox-studio:left-width'
const RIGHT_WIDTH_KEY = 'sandbox-studio:right-width'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const sessionId = computed(() => typeof route.params.sessionId === 'string' ? route.params.sessionId.trim() : '')
const shortSessionId = computed(() => sessionId.value.length > 22
  ? `${sessionId.value.slice(0, 10)}…${sessionId.value.slice(-8)}`
  : sessionId.value)

const booting = ref(false)
const bootError = ref('')
const capabilities = ref<SandboxStudioCapabilities | null>(null)
const selectedSandboxConfigId = ref('')
const files = ref<SandboxFileEntry[]>([])
const artifacts = ref<SandboxArtifactManifest[]>([])
const auditEntries = ref<SandboxAuditEntry[]>([])
const auditCursor = ref<string | number | undefined>(undefined)
const filesLoading = ref(false)
const auditLoading = ref(false)
const uploading = ref(false)
const previewSelection = ref<SandboxPreviewSelection | null>(null)
const rightTab = ref<'preview' | 'audit'>('preview')
const sessionInput = ref('')
const workspaceElement = ref<HTMLElement | null>(null)
const previewComponent = ref<any>(null)

let terminalSequence = 0
const terminalTabs = reactive<TerminalTab[]>([])
const terminalRefs = new Map<string, any>()
const activeTerminalKey = ref('')
let refreshTimer: number | undefined

const leftVisible = ref(true)
const rightVisible = ref(true)
const leftWidth = ref(276)
const rightWidth = ref(400)
const resizingPane = ref<ResizePane>('')
let resizeStartX = 0
let resizeStartWidth = 0

const backendOptions = computed(() => (capabilities.value?.backends || []).map((backend) => ({
  label: backend.name,
  value: backend.id,
  disabled: !backend.available,
  content: backend.reason || backend.name,
})))
const selectedBackend = computed<SandboxBackendOption | undefined>(() =>
  capabilities.value?.backends.find((backend) => backend.id === selectedSandboxConfigId.value),
)
const maxTerminals = computed(() => Math.max(1, capabilities.value?.limits?.max_terminals || 2))
const workspaceStyle = computed(() => ({
  '--sandbox-left-width': leftVisible.value ? `${leftWidth.value}px` : '0px',
  '--sandbox-left-divider': leftVisible.value ? '5px' : '0px',
  '--sandbox-right-width': rightVisible.value ? `${rightWidth.value}px` : '0px',
  '--sandbox-right-divider': rightVisible.value ? '5px' : '0px',
}))

function initialTerminalState(): SandboxTerminalState {
  return {
    phase: 'idle',
    lastSeq: 0,
    lastExecutionSeq: 0,
    lastHeartbeatAt: Date.now(),
    reconnectAttempt: 0,
    replayGap: false,
  }
}

function addTerminal(): void {
  if (terminalTabs.length >= maxTerminals.value) {
    MessagePlugin.warning(t('sandboxStudio.terminal.limitReached'))
    return
  }
  terminalSequence += 1
  const key = `terminal-${Date.now()}-${terminalSequence}`
  terminalTabs.push({ key, number: terminalSequence, state: initialTerminalState() })
  activeTerminalKey.value = key
}

function closeTerminal(key: string): void {
  const index = terminalTabs.findIndex((tab) => tab.key === key)
  if (index < 0) return
  terminalRefs.get(key)?.signal?.('SIGTERM')
  terminalRefs.delete(key)
  terminalTabs.splice(index, 1)
  if (!terminalTabs.length) addTerminal()
  else if (activeTerminalKey.value === key) {
    activeTerminalKey.value = terminalTabs[Math.min(index, terminalTabs.length - 1)].key
  }
}

function setTerminalRef(key: string, value: any): void {
  if (value) terminalRefs.set(key, value)
  else terminalRefs.delete(key)
}

function updateTerminalState(key: string, state: SandboxTerminalState): void {
  const tab = terminalTabs.find((candidate) => candidate.key === key)
  if (tab) tab.state = state
}

function scheduleWorkspaceRefresh(): void {
  if (refreshTimer !== undefined) window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => {
    refreshTimer = undefined
    void Promise.allSettled([loadFiles(), loadArtifacts(), loadAudit(true)])
  }, 600)
}

function onTerminalActivity(frame: SandboxServerFrame): void {
  if (frame.type === 'execution' || frame.type === 'exit') scheduleWorkspaceRefresh()
}

function formatBytes(value: number): string {
  if (value < 1024) return `${value} B`
  if (value < 1024 ** 2) return `${(value / 1024).toFixed(1)} KB`
  if (value < 1024 ** 3) return `${(value / 1024 ** 2).toFixed(1)} MB`
  return `${(value / 1024 ** 3).toFixed(1)} GB`
}

function openSession(): void {
  const value = sessionInput.value.trim()
  if (value) router.push(`/platform/sandbox-studio/${encodeURIComponent(value)}`)
}

async function loadCapabilities(requestedConfigId = ''): Promise<void> {
  capabilities.value = await getSandboxStudioCapabilities(sessionId.value, requestedConfigId || undefined)
  const availableBackends = capabilities.value.backends.filter((backend) => backend.available)
  const preferred = capabilities.value.default_sandbox_config_id
  if (preferred && availableBackends.some((backend) => backend.id === preferred)) {
    selectedSandboxConfigId.value = preferred
  } else if (!availableBackends.some((backend) => backend.id === selectedSandboxConfigId.value)) {
    selectedSandboxConfigId.value = availableBackends[0]?.id || ''
  }
}

async function switchBackend(configId: string): Promise<void> {
  if (!configId || configId === selectedSandboxConfigId.value) return
  for (const tab of terminalTabs) terminalRefs.get(tab.key)?.dispose?.()
  terminalRefs.clear()
  terminalTabs.splice(0)
  activeTerminalKey.value = ''
  selectedSandboxConfigId.value = configId
  try {
    await loadCapabilities(configId)
    if (capabilities.value?.terminal !== false) addTerminal()
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sandboxStudio.unavailable'))
  }
}

async function loadFiles(): Promise<void> {
  if (!sessionId.value || capabilities.value?.files === false) return
  filesLoading.value = true
  try {
    files.value = await listSandboxFiles(sessionId.value)
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sandboxStudio.files.loadFailed'))
  } finally {
    filesLoading.value = false
  }
}

async function loadArtifacts(): Promise<void> {
  if (!sessionId.value || capabilities.value?.artifacts === false) return
  try {
    artifacts.value = await listSandboxArtifacts(sessionId.value)
    if (!previewSelection.value && artifacts.value.length) selectArtifact(artifacts.value[0])
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sandboxStudio.artifacts.loadFailed'))
  }
}

async function loadAudit(reset: boolean): Promise<void> {
  if (!sessionId.value || capabilities.value?.audit === false || auditLoading.value) return
  auditLoading.value = true
  try {
    const page = await listSandboxAudit(sessionId.value, reset ? undefined : auditCursor.value)
    auditEntries.value = reset ? page.items : [...auditEntries.value, ...page.items]
    auditCursor.value = page.next_cursor
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sandboxStudio.audit.loadFailed'))
  } finally {
    auditLoading.value = false
  }
}

async function loadWorkspace(): Promise<void> {
  if (!sessionId.value) return
  booting.value = true
  bootError.value = ''
  previewSelection.value = null
  files.value = []
  artifacts.value = []
  auditEntries.value = []
  auditCursor.value = undefined
  try {
    await loadCapabilities()
    if (capabilities.value?.terminal === false && capabilities.value.files === false && capabilities.value.artifacts === false) {
      throw new Error(t('sandboxStudio.capabilityUnavailable'))
    }
    await Promise.allSettled([loadFiles(), loadArtifacts(), loadAudit(true)])
    if (!terminalTabs.length && capabilities.value?.terminal !== false) addTerminal()
  } catch (error: any) {
    bootError.value = error?.message || t('sandboxStudio.unavailable')
  } finally {
    booting.value = false
  }
}

function selectFile(entry: SandboxFileEntry): void {
  previewSelection.value = {
    path: entry.path,
    name: entry.name,
    mimeType: entry.mime_type,
    size: entry.size,
  }
  rightTab.value = 'preview'
  rightVisible.value = true
}

function selectArtifact(artifact: SandboxArtifactManifest): void {
  previewSelection.value = {
    path: artifact.entrypoint,
    name: artifact.entrypoint.split('/').pop() || artifact.title,
    mimeType: artifact.mime_type,
    kind: artifact.kind,
    size: artifact.size,
    thumbnailUrl: artifact.thumbnail_url,
    thumbnailPath: artifact.thumbnail_entrypoint,
  }
  rightTab.value = 'preview'
}

function artifactIcon(kind: string): string {
  if (kind === 'pptx' || kind === 'presentation') return 'file-powerpoint'
  if (kind === 'xlsx' || kind === 'spreadsheet') return 'file-excel'
  if (kind === 'html') return 'code'
  return 'file'
}

async function uploadFiles(nextFiles: File[], directory = ''): Promise<void> {
  if (!nextFiles.length || uploading.value) return
  uploading.value = true
  try {
    for (const file of nextFiles) await uploadSandboxFile(sessionId.value, file, directory)
    MessagePlugin.success(t('sandboxStudio.files.uploadSuccess', { count: nextFiles.length }))
    await Promise.allSettled([loadFiles(), loadArtifacts(), loadAudit(true)])
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sandboxStudio.files.uploadFailed'))
  } finally {
    uploading.value = false
  }
}

async function createDirectory(path: string, done: (error?: string) => void): Promise<void> {
  try {
    await createSandboxDirectory(sessionId.value, path)
    await loadFiles()
    done()
  } catch (error: any) {
    done(error?.message || t('sandboxStudio.files.operationFailed'))
  }
}

async function moveFile(path: string, newPath: string, done: (error?: string) => void): Promise<void> {
  try {
    await moveSandboxFile(sessionId.value, path, newPath)
    if (previewSelection.value?.path === path) previewSelection.value = null
    await Promise.allSettled([loadFiles(), loadArtifacts(), loadAudit(true)])
    done()
  } catch (error: any) {
    done(error?.message || t('sandboxStudio.files.operationFailed'))
  }
}

async function deleteFile(path: string): Promise<void> {
  try {
    await deleteSandboxFile(sessionId.value, path)
    if (previewSelection.value?.path === path) previewSelection.value = null
    MessagePlugin.success(t('sandboxStudio.files.deleteSuccess'))
    await Promise.allSettled([loadFiles(), loadArtifacts(), loadAudit(true)])
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sandboxStudio.files.operationFailed'))
  }
}

function handleSandboxDrop(event: Event): void {
  const detail = (event as CustomEvent<{ files?: File[] }>).detail
  const dropped = Array.from(detail?.files || [])
  if (dropped.length) void uploadFiles(dropped)
}

function restorePaneWidths(): void {
  const savedLeft = Number(localStorage.getItem(LEFT_WIDTH_KEY))
  const savedRight = Number(localStorage.getItem(RIGHT_WIDTH_KEY))
  if (Number.isFinite(savedLeft)) leftWidth.value = Math.min(480, Math.max(220, savedLeft))
  if (Number.isFinite(savedRight)) rightWidth.value = Math.min(640, Math.max(300, savedRight))
}

function startResize(pane: Exclude<ResizePane, ''>, event: PointerEvent): void {
  event.preventDefault()
  resizingPane.value = pane
  resizeStartX = event.clientX
  resizeStartWidth = pane === 'left' ? leftWidth.value : rightWidth.value
  document.addEventListener('pointermove', onResize)
  document.addEventListener('pointerup', stopResize, { once: true })
}

function onResize(event: PointerEvent): void {
  if (!resizingPane.value) return
  const delta = event.clientX - resizeStartX
  if (resizingPane.value === 'left') leftWidth.value = Math.min(480, Math.max(220, resizeStartWidth + delta))
  else rightWidth.value = Math.min(640, Math.max(300, resizeStartWidth - delta))
}

function stopResize(): void {
  if (resizingPane.value === 'left') localStorage.setItem(LEFT_WIDTH_KEY, String(leftWidth.value))
  if (resizingPane.value === 'right') localStorage.setItem(RIGHT_WIDTH_KEY, String(rightWidth.value))
  resizingPane.value = ''
  document.removeEventListener('pointermove', onResize)
  nextTick(() => terminalRefs.forEach((terminal) => terminal.fit?.()))
}

watch(sessionId, () => {
  terminalRefs.clear()
  terminalTabs.splice(0)
  activeTerminalKey.value = ''
  if (sessionId.value) void loadWorkspace()
})

watch([leftVisible, rightVisible, activeTerminalKey], () => {
  nextTick(() => terminalRefs.get(activeTerminalKey.value)?.fit?.())
})

onMounted(() => {
  restorePaneWidths()
  window.addEventListener('weknora:sandbox-file-drop', handleSandboxDrop)
  if (sessionId.value) void loadWorkspace()
})

onBeforeUnmount(() => {
  if (refreshTimer !== undefined) window.clearTimeout(refreshTimer)
  document.removeEventListener('pointermove', onResize)
  window.removeEventListener('weknora:sandbox-file-drop', handleSandboxDrop)
})
</script>

<style scoped lang="less">
.sandbox-studio {
  display: flex;
  min-width: 0;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  background: var(--td-bg-color-page);
  color: var(--td-text-color-primary);
}

.sandbox-studio__header {
  z-index: 3;
  display: flex;
  min-height: 58px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 7px 12px 7px 16px;
  border-bottom: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
}

.sandbox-studio__heading {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 10px;

  h1 { margin: 0; font-size: 17px; line-height: 1.25; }
  p { margin: 2px 0 0; color: var(--td-text-color-placeholder); font-size: 11px; }
  code { font-family: var(--app-font-family-mono, monospace); }
}

.sandbox-studio__logo {
  display: flex;
  width: 34px;
  height: 34px;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  border-radius: 9px;
  background: linear-gradient(135deg, var(--td-brand-color), #7c3aed);
  color: white;
  font-size: 18px;
  box-shadow: 0 5px 16px rgba(0, 82, 217, 0.18);
}

.sandbox-studio__header-controls,
.sandbox-studio__panel-toggles {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
}

.sandbox-studio__backend-mark { display: flex; }
.sandbox-studio__backend-select { width: 160px; }
.sandbox-studio__panel-toggles { padding-left: 6px; border-left: 1px solid var(--td-component-stroke); }
.sandbox-studio__panel-toggles :deep(.t-button.is-active) { color: var(--td-brand-color); background: var(--td-brand-color-light); }

.sandbox-studio__landing,
.sandbox-studio__page-state {
  display: flex;
  flex: 1;
  min-height: 0;
  align-items: center;
  justify-content: center;
  padding: 32px;
}

.sandbox-studio__landing-card {
  width: min(520px, 100%);
  padding: 38px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 14px;
  background: var(--td-bg-color-container);
  text-align: center;
  box-shadow: var(--td-shadow-2);

  h2 { margin: 16px 0 7px; font-size: 22px; }
  p { margin: 0 auto 22px; color: var(--td-text-color-secondary); line-height: 1.6; }
  form { display: flex; gap: 8px; }
  > span:last-child { display: block; margin-top: 12px; color: var(--td-text-color-placeholder); font-size: 11px; }
}

.sandbox-studio__landing-icon {
  display: inline-flex;
  width: 56px;
  height: 56px;
  align-items: center;
  justify-content: center;
  border-radius: 16px;
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
  font-size: 27px;
}

.sandbox-studio__page-state {
  gap: 10px;
  color: var(--td-text-color-secondary);
  text-align: center;
  flex-direction: column;

  h2 { margin: 6px 0 0; color: var(--td-text-color-primary); }
  p { max-width: 560px; margin: 0 0 8px; }
  &.is-error > :deep(.t-icon) { color: var(--td-error-color); }
}

.sandbox-studio__workspace {
  display: grid;
  min-width: 0;
  min-height: 0;
  flex: 1;
  grid-template-columns:
    var(--sandbox-left-width)
    var(--sandbox-left-divider)
    minmax(360px, 1fr)
    var(--sandbox-right-divider)
    var(--sandbox-right-width);
  overflow: hidden;
  background: var(--td-bg-color-container);

  &.is-resizing { cursor: col-resize; user-select: none; }
}

.sandbox-studio__left-pane,
.sandbox-studio__right-pane,
.sandbox-studio__terminal-pane {
  display: flex;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  background: var(--td-bg-color-container);
  flex-direction: column;
}

.sandbox-studio__left-pane[aria-hidden='true'],
.sandbox-studio__right-pane[aria-hidden='true'] { visibility: hidden; }

.sandbox-studio__resizer {
  position: relative;
  z-index: 2;
  min-height: 0;
  background: var(--td-component-stroke);
  cursor: col-resize;

  &::after { position: absolute; inset: 0 -3px; content: ''; }
  &:hover { background: var(--td-brand-color); }
  &.is-hidden { pointer-events: none; visibility: hidden; }
}

.sandbox-studio__terminal-tabs,
.sandbox-studio__right-tabs {
  display: flex;
  min-height: 38px;
  flex: 0 0 auto;
  align-items: flex-end;
  justify-content: space-between;
  border-bottom: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
}

.sandbox-studio__terminal-tab-list { display: flex; min-width: 0; align-self: stretch; overflow-x: auto; }
.sandbox-studio__terminal-tab-list button,
.sandbox-studio__right-tabs button {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0 11px;
  border: 0;
  border-right: 1px solid var(--td-component-stroke);
  background: transparent;
  color: var(--td-text-color-secondary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;

  &.is-active { background: var(--td-bg-color-container); color: var(--td-text-color-primary); }
}

.sandbox-studio__tab-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--td-text-color-disabled);
  &.is-open { background: var(--td-success-color); }
  &.is-error,
  &.is-exited { background: var(--td-error-color); }
  &.is-reconnecting,
  &.is-attaching,
  &.is-connecting,
  &.is-ticketing { background: var(--td-warning-color); }
}

.sandbox-studio__tab-close { border-radius: 3px; color: var(--td-text-color-placeholder); }
.sandbox-studio__tab-close:hover { background: var(--td-bg-color-component-hover); color: var(--td-text-color-primary); }

.sandbox-studio__right-tabs { align-items: stretch; justify-content: flex-start; }
.sandbox-studio__right-tabs button { flex: 1; justify-content: center; border-right: 0; border-bottom: 2px solid transparent; }
.sandbox-studio__right-tabs button.is-active { border-bottom-color: var(--td-brand-color); color: var(--td-brand-color); }
.sandbox-studio__count { min-width: 16px; padding: 0 4px; border-radius: 8px; background: var(--td-bg-color-component); font-size: 10px; line-height: 16px; }

.sandbox-studio__artifacts {
  display: flex;
  min-height: 38px;
  flex: 0 0 auto;
  gap: 5px;
  padding: 5px 7px;
  overflow-x: auto;
  border-bottom: 1px solid var(--td-component-stroke);

  button {
    display: inline-flex;
    min-width: 0;
    max-width: 190px;
    flex: 0 0 auto;
    align-items: center;
    gap: 5px;
    padding: 4px 7px;
    border: 1px solid var(--td-component-stroke);
    border-radius: 5px;
    background: transparent;
    color: var(--td-text-color-secondary);
    cursor: pointer;
  }
  button.is-active { border-color: var(--td-brand-color); background: var(--td-brand-color-light); color: var(--td-brand-color); }
  button span { overflow: hidden; min-width: 0; text-overflow: ellipsis; white-space: nowrap; }
  button i { width: 6px; height: 6px; flex: 0 0 auto; border-radius: 50%; background: var(--td-success-color); }
  button i.is-pending { background: var(--td-warning-color); }
  button i.is-failed,
  button i.is-unsupported { background: var(--td-error-color); }
}

@media (max-width: 1180px) {
  .sandbox-studio__header-controls :deep(.t-tag) { display: none; }
  .sandbox-studio__backend-select { width: 136px; }
}
</style>
