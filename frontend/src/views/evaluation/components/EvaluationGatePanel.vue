<template>
  <section class="eval-gate-panel" :class="`eval-gate-panel--${status}`">
    <header>
      <div>
        <span class="eval-gate-panel__eyebrow">{{ t('evalOps.gate.title') }}</span>
        <h3>{{ t(`evalOps.gate.status.${status}`) }}</h3>
      </div>
      <EvaluationStatusTag :value="status" kind="gate" />
    </header>
    <p v-if="gate?.reason" class="eval-gate-panel__reason">{{ gate.reason }}</p>
    <details v-if="gate?.pairing" class="eval-gate-panel__pairing">
      <summary>{{ t('evalOps.gate.pairing') }} · {{ t('evalOps.gate.questionCounts', { originals: gate.pairing.candidate_originals, expanded: gate.pairing.candidate_expanded }) }}</summary>
      <pre>{{ JSON.stringify(gate.pairing, null, 2) }}</pre>
    </details>
    <ul v-if="gate?.reasons?.length" class="eval-gate-panel__reasons">
      <li v-for="reason in gate.reasons" :key="reason">{{ reason }}</li>
    </ul>
    <div v-if="gate?.rules?.length" class="eval-gate-panel__rules">
      <div v-for="rule in gate.rules" :key="String(rule.name || rule.metric || rule.key)" class="eval-gate-rule">
        <EvaluationStatusTag :value="rule.status" kind="gate" />
        <strong>{{ metricLabel(String(rule.name || rule.metric || rule.key || 'metric')) }}</strong>
        <span>{{ rule.reason || ruleSummary(rule) }}</span>
      </div>
    </div>
    <div v-if="gate?.baseline_run_id" class="eval-gate-panel__baseline">
      {{ t('evalOps.gate.baseline') }} <code>{{ gate.baseline_run_id }}</code>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvaluationGate, EvaluationGateRule } from '@/api/evaluation'
import EvaluationStatusTag from './EvaluationStatusTag.vue'
import { canonicalGateStatus, formatMetricValue } from '../evaluationViewModel'

const props = defineProps<{ gate?: EvaluationGate | null }>()
const { t, te, locale } = useI18n()
const status = computed(() => canonicalGateStatus(props.gate?.status))

function metricLabel(name: string): string {
  const normalized = name.toLowerCase().replace(/[.@/\s-]+/g, '_')
  const key = `evalOps.metrics.names.${normalized}`
  return te(key) ? t(key) : name.replace(/_/g, ' ')
}

function ruleSummary(rule: EvaluationGateRule): string {
  const parts: string[] = []
  if (rule.value !== null && rule.value !== undefined) parts.push(formatMetricValue(rule.value, rule.unit, locale.value))
  if (rule.absolute_min !== null && rule.absolute_min !== undefined) {
    parts.push(`${t('evalOps.gate.absoluteMin')} ${formatMetricValue(rule.absolute_min, rule.unit, locale.value)}`)
  }
  if (rule.max_regression !== null && rule.max_regression !== undefined) {
    parts.push(`${t('evalOps.gate.maxRegression')} ${formatMetricValue(rule.max_regression, rule.unit, locale.value)}`)
  }
  return parts.join(' · ')
}
</script>

<style scoped lang="less">
.eval-gate-panel { padding: 18px 20px; border: 1px solid var(--td-component-stroke); border-left-width: 4px; border-radius: 12px; background: var(--td-bg-color-container); }
.eval-gate-panel--pass { border-left-color: var(--td-success-color); }
.eval-gate-panel--fail { border-left-color: var(--td-error-color); }
.eval-gate-panel--inconclusive { border-left-color: var(--td-warning-color); }
.eval-gate-panel header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; }
.eval-gate-panel__eyebrow { color: var(--td-text-color-placeholder); font-size: 11px; text-transform: uppercase; letter-spacing: .06em; }
.eval-gate-panel h3 { margin: 3px 0 0; color: var(--td-text-color-primary); font-size: 18px; }
.eval-gate-panel__reason { margin: 12px 0 0; color: var(--td-text-color-secondary); }
.eval-gate-panel__pairing { margin-top: 12px; color: var(--td-text-color-secondary); font-size: 13px; }
.eval-gate-panel__pairing summary { cursor: pointer; }
.eval-gate-panel__pairing pre { max-height: 320px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
.eval-gate-panel__reasons { margin: 10px 0 0; padding-left: 20px; color: var(--td-text-color-secondary); font-size: 13px; }
.eval-gate-panel__rules { display: grid; gap: 8px; margin-top: 14px; }
.eval-gate-rule { display: grid; grid-template-columns: auto minmax(90px, .5fr) minmax(160px, 1fr); align-items: center; gap: 10px; padding: 9px 10px; border-radius: 8px; background: var(--td-bg-color-secondarycontainer); font-size: 12px; }
.eval-gate-rule strong { color: var(--td-text-color-primary); }
.eval-gate-rule span { color: var(--td-text-color-secondary); }
.eval-gate-panel__baseline { margin-top: 12px; color: var(--td-text-color-placeholder); font-size: 11px; }
.eval-gate-panel code { color: var(--td-text-color-secondary); }
@media (max-width: 720px) { .eval-gate-rule { grid-template-columns: auto 1fr; } .eval-gate-rule > span:last-child { grid-column: 1 / -1; } }
</style>
