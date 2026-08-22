<template>
  <section class="sandbox-preview">
    <header v-if="selection" class="sandbox-preview__toolbar">
      <div class="sandbox-preview__title">
        <t-icon :name="previewIcon" />
        <span :title="selection.path">{{ selection.name }}</span>
        <t-tag size="small" variant="light">{{ previewKind.toUpperCase() }}</t-tag>
      </div>
      <div class="sandbox-preview__actions">
        <span v-if="selection.size !== undefined">{{ formatBytes(selection.size) }}</span>
        <t-button size="small" variant="text" shape="square" :title="t('sandboxStudio.preview.download')" @click="download">
          <template #icon><t-icon name="download" /></template>
        </t-button>
        <t-button size="small" variant="text" shape="square" :title="t('sandboxStudio.refresh')" @click="load">
          <template #icon><t-icon name="refresh" /></template>
        </t-button>
      </div>
    </header>

    <div v-if="!selection" class="sandbox-preview__state">
      <t-icon name="browse" size="38px" />
      <strong>{{ t('sandboxStudio.preview.emptyTitle') }}</strong>
      <span>{{ t('sandboxStudio.preview.emptyHint') }}</span>
    </div>
    <div v-else-if="loading" class="sandbox-preview__state">
      <t-loading size="medium" />
      <span>{{ t('sandboxStudio.preview.loading') }}</span>
    </div>
    <div v-else-if="error" class="sandbox-preview__state is-error">
      <t-icon name="error-circle" size="36px" />
      <strong>{{ t('sandboxStudio.preview.failed') }}</strong>
      <span>{{ error }}</span>
      <t-button size="small" @click="load">{{ t('sandboxStudio.retry') }}</t-button>
    </div>
    <div v-else-if="previewKind === 'unsupported'" class="sandbox-preview__state">
      <t-icon name="file-unknown" size="38px" />
      <strong>{{ t('sandboxStudio.preview.unsupported') }}</strong>
      <span>{{ t('sandboxStudio.preview.unsupportedHint') }}</span>
    </div>

    <div v-else-if="previewKind === 'pptx' && pptxData" class="sandbox-preview__pptx">
      <vue-office-pptx
        v-if="!pptxFailed"
        :src="pptxData"
        @error="onPptxError"
      />
      <div v-else-if="selection.thumbnailUrl || thumbnailObjectUrl" class="sandbox-preview__pptx-fallback">
        <img :src="thumbnailObjectUrl || selection.thumbnailUrl" :alt="selection.name" referrerpolicy="no-referrer" />
        <p>{{ t('sandboxStudio.preview.pptxFallback') }}</p>
      </div>
    </div>

    <div v-else-if="previewKind === 'xlsx' && workbookSheets.length" class="sandbox-preview__xlsx">
      <div class="sandbox-preview__sheet-tabs">
        <button
          v-for="(sheet, index) in workbookSheets"
          :key="sheet.name"
          type="button"
          :class="{ 'is-active': activeSheetIndex === index }"
          @click="activeSheetIndex = index"
        >
          {{ sheet.name }}
        </button>
      </div>
      <div class="sandbox-preview__table-wrap">
        <table>
          <tbody>
            <tr v-for="(row, rowIndex) in activeSheet?.rows || []" :key="rowIndex">
              <th>{{ rowIndex + 1 }}</th>
              <td v-for="(cell, columnIndex) in row" :key="columnIndex">{{ cell }}</td>
            </tr>
          </tbody>
        </table>
        <t-empty v-if="!activeSheet?.rows.length" size="small" :description="t('sandboxStudio.preview.emptySheet')" />
      </div>
      <p v-if="workbookTruncated || activeSheet?.truncated" class="sandbox-preview__limit-note">
        {{ t('sandboxStudio.preview.xlsxLimit') }}
      </p>
    </div>

    <iframe
      v-else-if="previewKind === 'html'"
      class="sandbox-preview__html"
      sandbox="allow-scripts"
      referrerpolicy="no-referrer"
      :title="selection.name"
      :srcdoc="htmlSrcdoc"
    />

    <div v-else-if="previewKind === 'image' && objectUrl" class="sandbox-preview__image">
      <img :src="objectUrl" :alt="selection.name" />
    </div>

    <pre v-else-if="previewKind === 'text'" class="sandbox-preview__text"><code>{{ textContent }}</code></pre>
  </section>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getSandboxFileContent } from '@/api/sandbox-studio'
import { buildSandboxHtmlSrcdoc, resolveSandboxPreviewKind } from '@/features/sandbox-studio/preview'

export interface SandboxPreviewSelection {
  path: string
  name: string
  mimeType?: string
  kind?: string
  size?: number
  thumbnailUrl?: string
  thumbnailPath?: string
}

interface WorkbookSheet {
  name: string
  rows: string[][]
  truncated: boolean
}

const MAX_SHEETS = 10
const MAX_ROWS = 500
const MAX_COLUMNS = 100
const MAX_TEXT_CHARS = 2_000_000
const VueOfficePptx = defineAsyncComponent(() => import('@vue-office/pptx'))

const props = defineProps<{
  sessionId: string
  selection: SandboxPreviewSelection | null
}>()

const { t } = useI18n()
const loading = ref(false)
const error = ref('')
const pptxFailed = ref(false)
const pptxData = shallowRef<ArrayBuffer | null>(null)
const workbookSheets = shallowRef<WorkbookSheet[]>([])
const workbookTruncated = ref(false)
const activeSheetIndex = ref(0)
const htmlSrcdoc = ref('')
const objectUrl = ref('')
const thumbnailObjectUrl = ref('')
const textContent = ref('')
let activeBlob: Blob | null = null
let loadGeneration = 0

const previewKind = computed(() => resolveSandboxPreviewKind(
  props.selection?.name || '',
  props.selection?.mimeType,
  props.selection?.kind,
))
const activeSheet = computed(() => workbookSheets.value[activeSheetIndex.value])
const previewIcon = computed(() => {
  if (previewKind.value === 'pptx') return 'file-powerpoint'
  if (previewKind.value === 'xlsx') return 'file-excel'
  if (previewKind.value === 'html') return 'code'
  if (previewKind.value === 'image') return 'image'
  return 'file'
})

function cleanup(): void {
  if (objectUrl.value) URL.revokeObjectURL(objectUrl.value)
  if (thumbnailObjectUrl.value) URL.revokeObjectURL(thumbnailObjectUrl.value)
  objectUrl.value = ''
  thumbnailObjectUrl.value = ''
  activeBlob = null
  pptxData.value = null
  workbookSheets.value = []
  workbookTruncated.value = false
  activeSheetIndex.value = 0
  htmlSrcdoc.value = ''
  textContent.value = ''
  pptxFailed.value = false
}

async function renderWorkbook(blob: Blob): Promise<void> {
  const XLSX = await import('xlsx')
  const buffer = await blob.arrayBuffer()
  const workbook = XLSX.read(buffer, {
    type: 'array',
    cellFormula: false,
    cellHTML: false,
    cellText: true,
  })
  workbookTruncated.value = workbook.SheetNames.length > MAX_SHEETS
  workbookSheets.value = workbook.SheetNames.slice(0, MAX_SHEETS).map((name) => {
    const sheet = workbook.Sheets[name]
    const decoded = sheet['!ref'] ? XLSX.utils.decode_range(sheet['!ref']) : null
    const range = decoded ? {
      s: decoded.s,
      e: {
        r: Math.min(decoded.e.r, decoded.s.r + MAX_ROWS - 1),
        c: Math.min(decoded.e.c, decoded.s.c + MAX_COLUMNS - 1),
      },
    } : undefined
    const rows = XLSX.utils.sheet_to_json<(string | number | boolean | null)[]>(sheet, {
      header: 1,
      raw: false,
      defval: '',
      blankrows: false,
      range,
    }).map((row) => row.slice(0, MAX_COLUMNS).map((cell) => cell === null ? '' : String(cell)))
    return {
      name,
      rows: rows.slice(0, MAX_ROWS),
      truncated: Boolean(decoded && (
        decoded.e.r - decoded.s.r + 1 > MAX_ROWS ||
        decoded.e.c - decoded.s.c + 1 > MAX_COLUMNS
      )),
    }
  })
}

async function load(): Promise<void> {
  const selection = props.selection
  if (!selection || !props.sessionId) {
    cleanup()
    return
  }
  const generation = ++loadGeneration
  cleanup()
  error.value = ''
  loading.value = true
  try {
    const blob = await getSandboxFileContent(props.sessionId, selection.path)
    if (generation !== loadGeneration) return
    activeBlob = blob
    switch (previewKind.value) {
      case 'pptx':
        pptxData.value = await blob.arrayBuffer()
        break
      case 'xlsx':
        await renderWorkbook(blob)
        break
      case 'html':
        htmlSrcdoc.value = buildSandboxHtmlSrcdoc(await blob.text())
        break
      case 'image':
        objectUrl.value = URL.createObjectURL(blob)
        break
      case 'text': {
        const value = await blob.text()
        textContent.value = value.length > MAX_TEXT_CHARS
          ? `${value.slice(0, MAX_TEXT_CHARS)}\n\n${t('sandboxStudio.preview.textTruncated')}`
          : value
        break
      }
    }
  } catch (reason: any) {
    if (generation === loadGeneration) error.value = reason?.message || t('sandboxStudio.preview.failed')
  } finally {
    if (generation === loadGeneration) loading.value = false
  }
}

async function onPptxError(reason: any): Promise<void> {
  pptxFailed.value = true
  if (props.selection?.thumbnailPath) {
    try {
      const thumbnail = await getSandboxFileContent(props.sessionId, props.selection.thumbnailPath)
      thumbnailObjectUrl.value = URL.createObjectURL(thumbnail)
      return
    } catch {
      // Fall through to the renderer error below.
    }
  }
  if (!props.selection?.thumbnailUrl) {
    error.value = reason?.message || t('sandboxStudio.preview.failed')
  }
}

function download(): void {
  if (!activeBlob || !props.selection) return
  const url = URL.createObjectURL(activeBlob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = props.selection.name
  anchor.rel = 'noopener'
  anchor.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1_000)
}

function formatBytes(value: number): string {
  if (value < 1024) return `${value} B`
  if (value < 1024 ** 2) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / 1024 ** 2).toFixed(1)} MB`
}

watch(() => [
  props.sessionId, props.selection?.path, props.selection?.mimeType,
  props.selection?.kind, props.selection?.thumbnailPath,
], load, { immediate: true })
onBeforeUnmount(() => {
  loadGeneration += 1
  cleanup()
})

defineExpose({ load })
</script>

<style scoped lang="less">
.sandbox-preview {
  display: flex;
  min-width: 0;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  background: var(--td-bg-color-container);
}

.sandbox-preview__toolbar {
  display: flex;
  min-height: 42px;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 7px 0 11px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.sandbox-preview__title,
.sandbox-preview__actions {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
}

.sandbox-preview__title > span:nth-child(2) {
  overflow: hidden;
  min-width: 0;
  font-size: 13px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sandbox-preview__actions {
  flex: 0 0 auto;
  color: var(--td-text-color-placeholder);
  font-size: 11px;
}

.sandbox-preview__state {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 28px;
  color: var(--td-text-color-placeholder);
  text-align: center;
  flex-direction: column;

  strong { color: var(--td-text-color-primary); }
  &.is-error > :deep(.t-icon) { color: var(--td-error-color); }
}

.sandbox-preview__pptx,
.sandbox-preview__xlsx,
.sandbox-preview__image,
.sandbox-preview__text,
.sandbox-preview__html {
  flex: 1;
  min-width: 0;
  min-height: 0;
}

.sandbox-preview__pptx { overflow: auto; }
.sandbox-preview__pptx :deep(.vue-office-pptx) { min-height: 100%; }

.sandbox-preview__pptx-fallback,
.sandbox-preview__image {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 14px;
  overflow: auto;
  flex-direction: column;
  color: var(--td-text-color-secondary);
  font-size: 12px;

  img { max-width: 100%; max-height: 100%; object-fit: contain; }
}

.sandbox-preview__xlsx {
  display: flex;
  flex-direction: column;
}

.sandbox-preview__sheet-tabs {
  display: flex;
  min-height: 32px;
  flex: 0 0 auto;
  gap: 2px;
  padding: 4px 6px 0;
  overflow-x: auto;
  border-bottom: 1px solid var(--td-component-stroke);

  button {
    flex: 0 0 auto;
    padding: 4px 9px;
    border: 0;
    border-radius: 4px 4px 0 0;
    background: transparent;
    color: var(--td-text-color-secondary);
    cursor: pointer;
  }
  button.is-active { background: var(--td-brand-color-light); color: var(--td-brand-color); }
}

.sandbox-preview__table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.sandbox-preview__table-wrap table {
  border-spacing: 0;
  border-collapse: separate;
  font-size: 12px;
  white-space: nowrap;

  th,
  td {
    min-width: 80px;
    max-width: 320px;
    padding: 5px 8px;
    overflow: hidden;
    border-right: 1px solid var(--td-component-stroke);
    border-bottom: 1px solid var(--td-component-stroke);
    text-overflow: ellipsis;
  }
  th {
    position: sticky;
    left: 0;
    z-index: 1;
    min-width: 36px;
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-text-color-placeholder);
    text-align: right;
  }
}

.sandbox-preview__limit-note {
  flex: 0 0 auto;
  margin: 0;
  padding: 6px 9px;
  border-top: 1px solid var(--td-component-stroke);
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-8);
  font-size: 11px;
}

.sandbox-preview__html {
  width: 100%;
  border: 0;
  background: #fff;
}

.sandbox-preview__text {
  box-sizing: border-box;
  margin: 0;
  padding: 12px;
  overflow: auto;
  color: var(--td-text-color-primary);
  font-family: var(--app-font-family-mono, monospace);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
