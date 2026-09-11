<template>
  <t-tag :theme="theme" :variant="kind === 'gate' ? 'light' : 'light-outline'" size="small">
    <template #icon>
      <t-icon v-if="icon" :name="icon" :class="{ 'eval-status-spin': status === 'running' }" />
    </template>
    {{ label }}
  </t-tag>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvaluationRun } from '@/api/evaluation'
import { canonicalGateStatus, canonicalRunStatus, runDisplayStatus } from '../evaluationViewModel'

const props = withDefaults(defineProps<{
  value?: string | null
  kind?: 'run' | 'gate' | 'case'
  run?: EvaluationRun
}>(), {
  value: '',
  kind: 'run',
})

const { t, te } = useI18n()
const status = computed(() => props.kind === 'gate'
  ? canonicalGateStatus(props.value)
  : props.kind === 'run' && props.run ? runDisplayStatus(props.run) : canonicalRunStatus(props.value))

const theme = computed<'success' | 'danger' | 'warning' | 'primary' | 'default'>(() => {
  if (status.value === 'pass' || status.value === 'success') return 'success'
  if (status.value === 'fail' || status.value === 'failed') return 'danger'
  if (status.value === 'inconclusive' || status.value === 'cancelled' || status.value === 'incomplete') return 'warning'
  if (status.value === 'running') return 'primary'
  return 'default'
})

const icon = computed(() => {
  if (status.value === 'pass' || status.value === 'success') return 'check-circle'
  if (status.value === 'fail' || status.value === 'failed') return 'close-circle'
  if (status.value === 'inconclusive') return 'help-circle'
  if (status.value === 'incomplete') return 'error-circle'
  if (status.value === 'cancelled') return 'minus-circle'
  if (status.value === 'running') return 'loading'
  if (status.value === 'pending') return 'time'
  return ''
})

const label = computed(() => {
  const prefix = props.kind === 'gate' ? 'evalOps.gate.status' : 'evalOps.status'
  const key = `${prefix}.${status.value}`
  return te(key) ? t(key) : (props.value || t('evalOps.common.unknown'))
})
</script>

<style scoped>
.eval-status-spin { animation: eval-status-spin .9s linear infinite; }
@keyframes eval-status-spin { to { transform: rotate(360deg); } }
</style>
