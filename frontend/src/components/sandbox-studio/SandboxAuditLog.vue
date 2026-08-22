<template>
  <section class="sandbox-audit">
    <header class="sandbox-audit__header">
      <div>
        <strong>{{ t('sandboxStudio.audit.title') }}</strong>
        <span>{{ t('sandboxStudio.audit.description') }}</span>
      </div>
      <t-button size="small" variant="text" shape="square" :loading="loading" :title="t('sandboxStudio.refresh')" @click="emit('refresh')">
        <template #icon><t-icon name="refresh" /></template>
      </t-button>
    </header>

    <div class="sandbox-audit__body">
      <div v-if="loading && !entries.length" class="sandbox-audit__state">
        <t-loading size="small" />
        <span>{{ t('sandboxStudio.loading') }}</span>
      </div>
      <t-empty v-else-if="!entries.length" size="small" :description="t('sandboxStudio.audit.empty')" />
      <ol v-else class="sandbox-audit__timeline">
        <li v-for="entry in entries" :key="entry.id" class="sandbox-audit-entry">
          <span class="sandbox-audit-entry__dot" :class="`is-${entry.outcome}`" />
          <div class="sandbox-audit-entry__card">
            <div class="sandbox-audit-entry__topline">
              <strong>{{ actionLabel(entry.action) }}</strong>
              <t-tag :theme="outcomeTheme(entry.outcome)" variant="light" size="small">
                {{ outcomeLabel(entry.outcome) }}
              </t-tag>
            </div>
            <code v-if="entry.command" class="sandbox-audit-entry__command">{{ entry.command }}</code>
            <span v-else-if="entry.target_path" class="sandbox-audit-entry__path">{{ entry.target_path }}</span>
            <div class="sandbox-audit-entry__meta">
              <time :datetime="entry.created_at">{{ formatTime(entry.created_at) }}</time>
              <span v-if="entry.duration_ms !== undefined">{{ entry.duration_ms }} ms</span>
              <span v-if="entry.exit_code !== undefined">exit {{ entry.exit_code }}</span>
            </div>
            <details v-if="entry.details || entry.terminal_id">
              <summary>{{ t('sandboxStudio.audit.details') }}</summary>
              <pre>{{ detailText(entry) }}</pre>
            </details>
          </div>
        </li>
      </ol>
      <t-button v-if="hasMore" block variant="text" :loading="loading" @click="emit('loadMore')">
        {{ t('sandboxStudio.audit.loadMore') }}
      </t-button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { SandboxAuditEntry } from '@/api/sandbox-studio'

withDefaults(defineProps<{
  entries: SandboxAuditEntry[]
  loading?: boolean
  hasMore?: boolean
}>(), {
  loading: false,
  hasMore: false,
})

const emit = defineEmits<{
  refresh: []
  loadMore: []
}>()

const { t, te, locale } = useI18n()

function actionLabel(action: string): string {
  const key = `sandboxStudio.audit.actions.${action.replaceAll('.', '_')}`
  if (te(key)) return t(key)
  return action.replace(/^sandbox\./, '').replaceAll(/[._-]+/g, ' ')
}

function outcomeLabel(outcome: string): string {
  const key = `sandboxStudio.audit.outcomes.${outcome}`
  return te(key) ? t(key) : outcome
}

function outcomeTheme(outcome: string): 'success' | 'danger' | 'warning' | 'default' {
  if (outcome === 'success' || outcome === 'accepted') return 'success'
  if (outcome === 'failed' || outcome === 'denied') return 'danger'
  if (outcome === 'partial' || outcome === 'canceled') return 'warning'
  return 'default'
}

function formatTime(value: string): string {
  try {
    return new Intl.DateTimeFormat(locale.value || 'zh-CN', {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    }).format(new Date(value))
  } catch {
    return value
  }
}

function detailText(entry: SandboxAuditEntry): string {
  const value = {
    terminal_id: entry.terminal_id,
    actor_user_id: entry.actor_user_id,
    details: entry.details,
  }
  return JSON.stringify(value, null, 2)
}
</script>

<style scoped lang="less">
.sandbox-audit {
  display: flex;
  min-width: 0;
  min-height: 0;
  flex: 1;
  flex-direction: column;
}

.sandbox-audit__header {
  display: flex;
  min-height: 52px;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 8px 7px 12px;
  border-bottom: 1px solid var(--td-component-stroke);

  > div { display: flex; min-width: 0; flex-direction: column; }
  span { color: var(--td-text-color-placeholder); font-size: 11px; }
}

.sandbox-audit__body {
  flex: 1;
  min-height: 0;
  padding: 10px;
  overflow: auto;
}

.sandbox-audit__state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 28px;
  color: var(--td-text-color-secondary);
}

.sandbox-audit__timeline {
  margin: 0;
  padding: 0;
  list-style: none;
}

.sandbox-audit-entry {
  position: relative;
  display: grid;
  grid-template-columns: 14px minmax(0, 1fr);
  gap: 5px;
  padding-bottom: 10px;

  &::before {
    position: absolute;
    top: 14px;
    bottom: -4px;
    left: 5px;
    width: 1px;
    background: var(--td-component-stroke);
    content: '';
  }
  &:last-child::before { display: none; }
}

.sandbox-audit-entry__dot {
  z-index: 1;
  width: 9px;
  height: 9px;
  margin-top: 4px;
  border: 2px solid var(--td-bg-color-container);
  border-radius: 50%;
  background: var(--td-text-color-placeholder);

  &.is-success,
  &.is-accepted { background: var(--td-success-color); }
  &.is-failed,
  &.is-denied { background: var(--td-error-color); }
  &.is-partial,
  &.is-canceled { background: var(--td-warning-color); }
}

.sandbox-audit-entry__card {
  min-width: 0;
  padding: 8px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 6px;
  background: var(--td-bg-color-secondarycontainer);
}

.sandbox-audit-entry__topline {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: 12px;
}

.sandbox-audit-entry__command,
.sandbox-audit-entry__path {
  display: block;
  overflow: hidden;
  margin-top: 6px;
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family-mono, monospace);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sandbox-audit-entry__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 6px;
  color: var(--td-text-color-placeholder);
  font-size: 10px;
}

.sandbox-audit-entry details { margin-top: 6px; color: var(--td-text-color-secondary); font-size: 11px; }
.sandbox-audit-entry summary { cursor: pointer; }
.sandbox-audit-entry pre {
  max-height: 180px;
  margin: 6px 0 0;
  padding: 7px;
  overflow: auto;
  border-radius: 4px;
  background: var(--td-bg-color-container);
  font-family: var(--app-font-family-mono, monospace);
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
