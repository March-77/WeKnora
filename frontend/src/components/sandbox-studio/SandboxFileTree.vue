<template>
  <section class="sandbox-files">
    <header class="sandbox-panel-header">
      <div>
        <strong>{{ t('sandboxStudio.files.title') }}</strong>
        <span class="sandbox-panel-subtitle">/workspace/output</span>
      </div>
      <div class="sandbox-panel-actions">
        <t-tooltip :content="t('sandboxStudio.files.newDirectory')">
          <t-button size="small" variant="text" shape="square" :disabled="disabled" @click="openCreateDialog">
            <template #icon><t-icon name="folder-add" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip :content="t('sandboxStudio.files.upload')">
          <t-button size="small" variant="text" shape="square" :loading="uploading" :disabled="disabled" @click="openPicker">
            <template #icon><t-icon name="upload" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip :content="t('sandboxStudio.refresh')">
          <t-button size="small" variant="text" shape="square" :loading="loading" @click="emit('refresh')">
            <template #icon><t-icon name="refresh" /></template>
          </t-button>
        </t-tooltip>
      </div>
    </header>

    <button
      type="button"
      class="sandbox-files__root"
      :class="{ 'is-selected': selectedDirectory === '' }"
      @click="selectRoot"
    >
      <t-icon name="folder-open" />
      <span>output</span>
    </button>

    <div class="sandbox-files__body">
      <div v-if="loading && !entries.length" class="sandbox-files__state">
        <t-loading size="small" />
        <span>{{ t('sandboxStudio.loading') }}</span>
      </div>
      <t-empty v-else-if="!visibleNodes.length" size="small" :description="t('sandboxStudio.files.empty')" />
      <div v-else class="sandbox-files__tree" role="tree">
        <div
          v-for="row in visibleNodes"
          :key="row.node.path"
          class="sandbox-file-row"
          :class="{
            'is-selected': row.node.path === selectedPath || row.node.path === selectedDirectory,
            'is-directory': row.node.kind === 'directory',
          }"
          :style="{ '--tree-depth': String(row.depth) }"
          role="treeitem"
          :aria-expanded="row.node.kind === 'directory' ? expanded.has(row.node.path) : undefined"
          @click="selectNode(row.node)"
          @dblclick="row.node.kind === 'directory' && toggleDirectory(row.node.path)"
        >
          <button
            v-if="row.node.kind === 'directory'"
            type="button"
            class="sandbox-file-row__toggle"
            :aria-label="t('sandboxStudio.files.toggleDirectory')"
            @click.stop="toggleDirectory(row.node.path)"
          >
            <t-icon :name="expanded.has(row.node.path) ? 'chevron-down' : 'chevron-right'" />
          </button>
          <span v-else class="sandbox-file-row__spacer" />
          <t-icon :name="fileIcon(row.node)" class="sandbox-file-row__icon" />
          <span class="sandbox-file-row__name" :title="row.node.path">{{ row.node.name }}</span>
          <span v-if="row.node.kind === 'file' && row.node.size !== undefined" class="sandbox-file-row__size">
            {{ formatBytes(row.node.size) }}
          </span>
          <div class="sandbox-file-row__actions" @click.stop>
            <t-button size="small" variant="text" shape="square" :title="t('sandboxStudio.files.rename')" @click="openRenameDialog(row.node)">
              <template #icon><t-icon name="edit-1" /></template>
            </t-button>
            <t-button size="small" variant="text" shape="square" theme="danger" :title="t('sandboxStudio.files.delete')" @click="confirmDelete(row.node)">
              <template #icon><t-icon name="delete" /></template>
            </t-button>
          </div>
        </div>
      </div>
    </div>

    <input ref="fileInput" class="sandbox-files__input" type="file" multiple @change="onFileInput" />

    <t-dialog
      v-model:visible="dialogVisible"
      :header="dialogMode === 'create' ? t('sandboxStudio.files.newDirectory') : t('sandboxStudio.files.rename')"
      :confirm-btn="t('sandboxStudio.confirm')"
      :cancel-btn="t('common.cancel')"
      :confirm-loading="submitting"
      @confirm="submitDialog"
    >
      <t-input
        ref="dialogInput"
        v-model="dialogValue"
        :placeholder="dialogMode === 'create' ? t('sandboxStudio.files.directoryPlaceholder') : t('sandboxStudio.files.namePlaceholder')"
        :maxlength="200"
        @enter="submitDialog"
      />
      <p v-if="dialogError" class="sandbox-files__dialog-error">{{ dialogError }}</p>
    </t-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { DialogPlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import type { SandboxFileEntry } from '@/api/sandbox-studio'
import {
  buildSandboxFileTree,
  flattenSandboxFileTree,
  isSafeWorkspacePath,
  joinWorkspacePath,
  parentWorkspacePath,
} from '@/features/sandbox-studio/files'

const props = withDefaults(defineProps<{
  entries: SandboxFileEntry[]
  selectedPath?: string
  loading?: boolean
  uploading?: boolean
  disabled?: boolean
}>(), {
  selectedPath: '',
  loading: false,
  uploading: false,
  disabled: false,
})

const emit = defineEmits<{
  refresh: []
  select: [entry: SandboxFileEntry]
  upload: [files: File[], directory: string]
  createDirectory: [path: string, done: (error?: string) => void]
  move: [path: string, newPath: string, done: (error?: string) => void]
  delete: [path: string]
}>()

const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)
const dialogInput = ref<any>(null)
const expanded = ref(new Set<string>())
const selectedDirectory = ref('')
const dialogVisible = ref(false)
const dialogMode = ref<'create' | 'rename'>('create')
const dialogValue = ref('')
const dialogError = ref('')
const dialogTarget = ref<SandboxFileEntry | null>(null)
const submitting = ref(false)

const tree = computed(() => buildSandboxFileTree(props.entries))
const visibleNodes = computed(() => flattenSandboxFileTree(tree.value, expanded.value))

watch(
  () => props.entries,
  (entries) => {
    if (!entries.length) return
    const next = new Set(expanded.value)
    entries.filter((entry) => entry.kind === 'directory').slice(0, 8).forEach((entry) => next.add(entry.path))
    expanded.value = next
  },
  { immediate: true },
)

function toggleDirectory(path: string): void {
  const next = new Set(expanded.value)
  if (next.has(path)) next.delete(path)
  else next.add(path)
  expanded.value = next
}

function selectRoot(): void {
  selectedDirectory.value = ''
}

function selectNode(entry: SandboxFileEntry): void {
  if (entry.kind === 'directory') {
    selectedDirectory.value = entry.path
    if (!expanded.value.has(entry.path)) toggleDirectory(entry.path)
    return
  }
  selectedDirectory.value = parentWorkspacePath(entry.path)
  emit('select', entry)
}

function fileIcon(entry: SandboxFileEntry): string {
  if (entry.kind === 'directory') return expanded.value.has(entry.path) ? 'folder-open' : 'folder'
  const extension = entry.name.split('.').pop()?.toLowerCase()
  if (extension === 'pptx' || extension === 'ppt') return 'file-powerpoint'
  if (extension === 'xlsx' || extension === 'xls' || extension === 'csv') return 'file-excel'
  if (extension === 'html' || extension === 'htm') return 'code'
  if (extension === 'png' || extension === 'jpg' || extension === 'jpeg' || extension === 'webp') return 'image'
  return 'file'
}

function formatBytes(value: number): string {
  if (value < 1024) return `${value} B`
  if (value < 1024 ** 2) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / 1024 ** 2).toFixed(1)} MB`
}

function openPicker(): void {
  fileInput.value?.click()
}

function onFileInput(event: Event): void {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (files.length) emit('upload', files, selectedDirectory.value)
}

function focusDialogInput(): void {
  nextTick(() => dialogInput.value?.focus?.())
}

function openCreateDialog(): void {
  dialogMode.value = 'create'
  dialogTarget.value = null
  dialogValue.value = ''
  dialogError.value = ''
  dialogVisible.value = true
  focusDialogInput()
}

function openRenameDialog(entry: SandboxFileEntry): void {
  dialogMode.value = 'rename'
  dialogTarget.value = entry
  dialogValue.value = entry.name
  dialogError.value = ''
  dialogVisible.value = true
  focusDialogInput()
}

function validateName(name: string): string | null {
  if (!name) return t('sandboxStudio.files.nameRequired')
  if (name === '.' || name === '..' || /[\\/\0]/.test(name)) return t('sandboxStudio.files.invalidName')
  return null
}

function submitDialog(): void {
  if (submitting.value) return
  const name = dialogValue.value.trim()
  dialogError.value = validateName(name) || ''
  if (dialogError.value) return

  const path = dialogMode.value === 'create'
    ? joinWorkspacePath(selectedDirectory.value, name)
    : joinWorkspacePath(parentWorkspacePath(dialogTarget.value?.path || ''), name)
  if (!isSafeWorkspacePath(path)) {
    dialogError.value = t('sandboxStudio.files.invalidName')
    return
  }
  submitting.value = true
  const done = (error?: string) => {
    submitting.value = false
    if (error) {
      dialogError.value = error
      return
    }
    dialogVisible.value = false
  }
  if (dialogMode.value === 'create') emit('createDirectory', path, done)
  else emit('move', dialogTarget.value!.path, path, done)
}

function confirmDelete(entry: SandboxFileEntry): void {
  const dialog = DialogPlugin.confirm({
    header: t('sandboxStudio.files.deleteTitle'),
    body: t('sandboxStudio.files.deleteConfirm', { name: entry.name }),
    theme: 'danger',
    confirmBtn: t('common.delete'),
    cancelBtn: t('common.cancel'),
    onConfirm: () => {
      emit('delete', entry.path)
      dialog.destroy()
    },
  })
}
</script>

<style scoped lang="less">
.sandbox-files {
  display: flex;
  min-width: 0;
  min-height: 0;
  flex: 1;
  flex-direction: column;
}

.sandbox-panel-header {
  display: flex;
  min-height: 52px;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 8px 7px 12px;
  border-bottom: 1px solid var(--td-component-stroke);

  > div:first-child {
    display: flex;
    min-width: 0;
    flex-direction: column;
  }
}

.sandbox-panel-subtitle {
  overflow: hidden;
  color: var(--td-text-color-placeholder);
  font-family: var(--app-font-family-mono, monospace);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sandbox-panel-actions {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
}

.sandbox-files__root,
.sandbox-file-row {
  display: flex;
  width: 100%;
  min-height: 32px;
  align-items: center;
  gap: 6px;
  border: 0;
  background: transparent;
  color: var(--td-text-color-primary);
  font: inherit;
  text-align: left;
  cursor: pointer;

  &:hover,
  &.is-selected {
    background: var(--td-brand-color-light);
  }
}

.sandbox-files__root {
  flex: 0 0 auto;
  padding: 0 10px 0 14px;
  border-bottom: 1px solid var(--td-component-stroke);
  font-weight: 500;
}

.sandbox-files__body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 5px 0 10px;
}

.sandbox-files__state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 32px 12px;
  color: var(--td-text-color-secondary);
}

.sandbox-file-row {
  padding: 0 6px 0 calc(8px + var(--tree-depth) * 16px);
}

.sandbox-file-row__toggle {
  display: inline-flex;
  width: 18px;
  height: 24px;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  padding: 0;
  border: 0;
  background: none;
  color: var(--td-text-color-secondary);
  cursor: pointer;
}

.sandbox-file-row__spacer { width: 18px; flex: 0 0 auto; }
.sandbox-file-row__icon { flex: 0 0 auto; color: var(--td-text-color-secondary); }
.sandbox-file-row.is-directory .sandbox-file-row__icon { color: #d99b22; }

.sandbox-file-row__name {
  overflow: hidden;
  min-width: 0;
  flex: 1;
  font-size: 13px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sandbox-file-row__size {
  flex: 0 0 auto;
  color: var(--td-text-color-placeholder);
  font-size: 10px;
}

.sandbox-file-row__actions {
  display: none;
  align-items: center;
  background: inherit;
}

.sandbox-file-row:hover {
  .sandbox-file-row__size { display: none; }
  .sandbox-file-row__actions { display: flex; }
}

.sandbox-files__input { display: none; }
.sandbox-files__dialog-error { margin: 8px 0 0; color: var(--td-error-color); font-size: 12px; }
</style>
