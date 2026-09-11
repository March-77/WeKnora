<template>
  <div v-if="ordered.length" class="eval-stage-timeline">
    <article v-for="(stage, index) in ordered" :key="stage.id || `${stageName(stage)}-${index}`" class="eval-stage">
      <div class="eval-stage__rail">
        <span :class="`eval-stage__dot eval-stage__dot--${stageStatus(stage)}`">
          <t-icon :name="stageIcon(stage)" />
        </span>
        <i v-if="index < ordered.length - 1" />
      </div>
      <div class="eval-stage__body">
        <header>
          <div>
            <strong>{{ stageLabel(stage) }}</strong>
            <span v-if="stage.model_call_id"><code>{{ stage.model_call_id }}</code></span>
          </div>
          <span>{{ formatDuration(stage.duration_ms, locale) }}</span>
        </header>
        <t-alert v-if="stage.error_message" theme="error" :message="stage.error_message" />
        <details v-if="hasDetails(stage)">
          <summary>{{ t('evalOps.case.showStageDetails') }}</summary>
          <div class="eval-stage__details">
            <section v-if="stage.input_summary !== undefined || stage.input_snapshot !== undefined || stage.input !== undefined">
              <h4>{{ t('evalOps.case.stageInput') }}</h4>
              <pre>{{ pretty(stage.input_snapshot ?? stage.input_summary ?? stage.input) }}</pre>
            </section>
            <section v-if="stage.output_summary !== undefined || stage.output_snapshot !== undefined || stage.output !== undefined">
              <h4>{{ t('evalOps.case.stageOutput') }}</h4>
              <pre>{{ pretty(stage.output_summary ?? stage.output_snapshot ?? stage.output) }}</pre>
            </section>
            <section v-if="(stage.usage || stage.usage_snapshot) && Object.keys(stage.usage || stage.usage_snapshot || {}).length">
              <h4>{{ t('evalOps.case.stageUsage') }}</h4>
              <pre>{{ pretty(stage.usage || stage.usage_snapshot) }}</pre>
            </section>
          </div>
        </details>
      </div>
    </article>
  </div>
  <t-empty v-else :description="t('evalOps.case.noStages')" />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvaluationStage } from '@/api/evaluation'
import { canonicalRunStatus, formatDuration, sortStages, stageName } from '../evaluationViewModel'

const props = withDefaults(defineProps<{ stages?: EvaluationStage[] }>(), { stages: () => [] })
const { t, te, locale } = useI18n()
const ordered = computed(() => sortStages(props.stages))

function stageLabel(stage: EvaluationStage): string {
  const name = stageName(stage)
  const key = `evalOps.stages.${name}`
  return te(key) ? t(key) : name.replace(/_/g, ' ')
}

function stageStatus(stage: EvaluationStage): string {
  return canonicalRunStatus(stage.status || 'success')
}

function stageIcon(stage: EvaluationStage): string {
  const status = stageStatus(stage)
  if (status === 'failed') return 'close'
  if (status === 'running') return 'loading'
  if (status === 'pending') return 'time'
  return 'check'
}

function hasDetails(stage: EvaluationStage): boolean {
  return stage.input_summary !== undefined
    || stage.input_snapshot !== undefined
    || stage.input !== undefined
    || stage.output_summary !== undefined
		|| stage.output_snapshot !== undefined
    || stage.output !== undefined
    || Boolean((stage.usage || stage.usage_snapshot) && Object.keys(stage.usage || stage.usage_snapshot || {}).length)
}

function pretty(value: unknown): string {
  if (typeof value === 'string') return value
  try { return JSON.stringify(value, null, 2) } catch { return String(value ?? '') }
}
</script>

<style scoped lang="less">
.eval-stage-timeline { display: grid; gap: 0; }
.eval-stage { display: grid; grid-template-columns: 34px minmax(0, 1fr); gap: 12px; min-height: 72px; }
.eval-stage__rail { display: flex; flex-direction: column; align-items: center; }
.eval-stage__rail i { flex: 1; width: 1px; min-height: 26px; background: var(--td-component-stroke); }
.eval-stage__dot { width: 28px; height: 28px; display: grid; place-items: center; border-radius: 50%; background: var(--td-bg-color-secondarycontainer); color: var(--td-text-color-placeholder); }
.eval-stage__dot--success { color: var(--td-success-color); background: var(--td-success-color-light); }
.eval-stage__dot--running { color: var(--td-brand-color); background: var(--td-brand-color-light); }
.eval-stage__dot--failed { color: var(--td-error-color); background: var(--td-error-color-light); }
.eval-stage__body { min-width: 0; padding-bottom: 18px; }
.eval-stage__body > header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; min-height: 28px; }
.eval-stage__body > header > div { min-width: 0; display: flex; align-items: baseline; flex-wrap: wrap; gap: 8px; }
.eval-stage__body strong { color: var(--td-text-color-primary); font-size: 14px; }
.eval-stage__body header span { color: var(--td-text-color-placeholder); font-size: 11px; }
.eval-stage__body code { color: var(--td-text-color-secondary); }
.eval-stage details { margin-top: 8px; border: 1px solid var(--td-component-stroke); border-radius: 8px; overflow: hidden; }
.eval-stage summary { padding: 8px 10px; cursor: pointer; color: var(--td-text-color-secondary); font-size: 12px; background: var(--td-bg-color-secondarycontainer); }
.eval-stage__details { display: grid; gap: 12px; padding: 12px; }
.eval-stage__details h4 { margin: 0 0 5px; color: var(--td-text-color-secondary); font-size: 11px; }
.eval-stage__details pre { margin: 0; max-height: 320px; overflow: auto; padding: 10px; border-radius: 6px; background: var(--td-bg-color-page); color: var(--td-text-color-primary); white-space: pre-wrap; word-break: break-word; font-size: 11px; line-height: 1.55; }
</style>
