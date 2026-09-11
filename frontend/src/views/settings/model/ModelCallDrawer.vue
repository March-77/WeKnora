<template>
  <SettingDrawer
    :visible="visible"
    :title="t('evalOps.ledger.callDetail')"
    :description="call?.id || ''"
    icon="chart-bubble"
    width="620px"
    :min-width="480"
    :max-width="980"
    storage-key="setting-drawer:width:model-call-detail"
    hide-footer
    @update:visible="$emit('update:visible', $event)"
  >
    <template v-if="call">
      <section class="setting-drawer__section">
        <h4 class="setting-drawer__section-title">{{ t('evalOps.ledger.callSummary') }}</h4>
        <dl class="model-call-fields">
          <div v-for="field in summaryFields" :key="field.key"><dt>{{ field.label }}</dt><dd :class="{ mono: field.mono }">{{ field.value }}</dd></div>
        </dl>
      </section>
      <section v-if="call.run_id || call.request_id || call.session_id || call.case_id" class="setting-drawer__section">
        <h4 class="setting-drawer__section-title">{{ t('evalOps.ledger.linkage') }}</h4>
        <dl class="model-call-fields">
          <div v-if="call.run_id"><dt>run_id</dt><dd class="model-call-link"><code>{{ call.run_id }}</code><t-button size="small" variant="text" @click="$emit('open-run', call)">{{ t('evalOps.ledger.openRun') }}</t-button></dd></div>
          <div v-if="call.request_id"><dt>request_id</dt><dd class="mono">{{ call.request_id }}</dd></div>
          <div v-if="call.session_id"><dt>session_id</dt><dd class="mono">{{ call.session_id }}</dd></div>
          <div v-if="call.case_id"><dt>case_id</dt><dd class="mono">{{ call.case_id }}</dd></div>
        </dl>
      </section>
      <section class="setting-drawer__section">
        <h4 class="setting-drawer__section-title">{{ t('evalOps.ledger.rawRecord') }}</h4>
        <pre class="model-call-json">{{ JSON.stringify(call, null, 2) }}</pre>
      </section>
    </template>
  </SettingDrawer>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ModelCallLedgerRow } from '@/api/evaluation'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import { canonicalCacheStatus, formatDateTime, formatDuration, formatMetricValue } from '@/views/evaluation/evaluationViewModel'
import { modelCallDisplayName, modelCallTokenTotal } from './modelUsageState'

const props = defineProps<{ visible: boolean; call?: ModelCallLedgerRow | null }>()
defineEmits<{ 'update:visible': [value: boolean]; 'open-run': [call: ModelCallLedgerRow] }>()
const { t, locale } = useI18n()

const summaryFields = computed(() => {
  const call = props.call
  if (!call) return []
  const tokens = modelCallTokenTotal(call)
  return [
    { key: 'time', label: t('evalOps.ledger.columns.time'), value: formatDateTime(call.created_at, locale.value) },
    { key: 'model', label: t('evalOps.ledger.columns.model'), value: modelCallDisplayName(call) },
    { key: 'provider', label: t('evalOps.ledger.provider'), value: call.provider || '—' },
    { key: 'purpose', label: t('evalOps.ledger.columns.purpose'), value: call.purpose || '—' },
    { key: 'tokens', label: t('evalOps.ledger.columns.tokens'), value: tokens === null ? '—' : new Intl.NumberFormat(locale.value).format(tokens) },
    { key: 'cache', label: t('evalOps.ledger.columns.cache'), value: t(`evalOps.cache.${canonicalCacheStatus(call.cache_status)}`) },
    { key: 'cost', label: t('evalOps.ledger.columns.cost'), value: formatMetricValue(call.estimated_cost, call.currency || 'USD', locale.value) },
    { key: 'latency', label: t('evalOps.ledger.columns.latency'), value: formatDuration(call.latency_ms, locale.value) },
    { key: 'status', label: t('evalOps.ledger.columns.status'), value: call.status || call.error_type || '—' },
    { key: 'fingerprint', label: t('evalOps.runDetail.fingerprint'), value: call.config_fingerprint || '—', mono: true },
    { key: 'price', label: t('evalOps.ledger.priceVersion'), value: call.price_version || '—', mono: true },
  ]
})
</script>

<style scoped lang="less">
.model-call-fields { display: grid; gap: 0; margin: 0; }
.model-call-fields > div { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 14px; padding: 9px 0; border-bottom: 1px solid var(--td-component-stroke); }
.model-call-fields dt { color: var(--td-text-color-placeholder); font-size: 12px; }
.model-call-fields dd { min-width: 0; margin: 0; overflow-wrap: anywhere; color: var(--td-text-color-primary); font-size: 12px; }
.model-call-fields .mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.model-call-link { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.model-call-json { margin: 0; max-height: 440px; overflow: auto; padding: 12px; border-radius: 8px; background: var(--td-bg-color-secondarycontainer); white-space: pre-wrap; word-break: break-word; color: var(--td-text-color-primary); font-size: 11px; line-height: 1.55; }
</style>
