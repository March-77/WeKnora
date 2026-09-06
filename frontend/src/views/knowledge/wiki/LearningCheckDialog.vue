<template>
  <t-dialog
    v-model:visible="dialogVisible"
    :header="t(session?.quiz ? 'learningGraph.check.quizTitle' : 'learningGraph.check.title')"
    attach="body"
    top="5vh"
    width="640px"
    :dialog-style="{ maxHeight: '90vh', overflowY: 'auto' }"
    :footer="false"
    destroy-on-close
  >
    <t-loading :loading="loading">
      <div v-if="session" class="learning-check">
        <div class="check-heading">
          <div>
            <div class="check-node-title">{{ session.node_title || session.node_slug }}</div>
            <div class="check-subtitle">{{ t(session.quiz ? 'learningGraph.check.quizSubtitle' : 'learningGraph.check.subtitle') }}</div>
          </div>
          <div class="check-timer" :class="{ expired: remainingSeconds === 0 }" role="timer">
            <t-icon name="time" />
            <span>{{ timerText }}</span>
          </div>
        </div>

        <section v-if="material" class="check-section">
          <h4>{{ t('learningGraph.check.material') }}</h4>
          <p class="check-material">{{ material }}</p>
          <div v-if="session.source_refs?.length" class="source-refs">
            <t-tag v-for="ref in session.source_refs" :key="ref" size="small" variant="light">
              {{ ref }}
            </t-tag>
          </div>
        </section>

        <section v-if="!session.quiz && session.key_points?.length" class="check-section">
          <h4>{{ t('learningGraph.check.keyPoints') }}</h4>
          <ul class="key-point-list">
            <li v-for="point in session.key_points" :key="point">{{ point }}</li>
          </ul>
        </section>

        <section v-if="session.quiz" class="check-section">
          <p class="rubric-feedback">{{ t('learningGraph.check.quizHint') }}</p>
          <fieldset v-for="question in session.quiz.questions" :key="question.id" class="quiz-question">
            <legend>{{ question.prompt }}</legend>
            <label v-for="(option, index) in question.options" :key="index" class="quiz-option">
              <input v-model="answers[question.id]" type="radio" :name="`${session.id}-${question.id}`" :value="index" :disabled="submitting || Boolean(result)" />
              {{ option }}
            </label>
            <p v-if="result && question.rationale" class="rubric-feedback">{{ question.rationale }}</p>
          </fieldset>
        </section>
        <section v-else class="check-section">
          <p class="rubric-feedback">{{ t('learningGraph.check.exposureOnly') }}</p>
          <h4>{{ session.prompt || t('learningGraph.check.explanationPrompt') }}</h4>
          <t-textarea
            v-model="explanation"
            :placeholder="t('learningGraph.check.explanationPlaceholder')"
            :autosize="{ minRows: 5, maxRows: 10 }"
            :maxlength="4000"
            :disabled="submitting || Boolean(result)"
          />
        </section>

        <section v-if="result" class="rubric-card" aria-live="polite">
          <div class="rubric-header">
            <span>{{ t(session.quiz ? 'learningGraph.check.quizScore' : 'learningGraph.check.rubricTitle') }}</span>
            <strong>{{ learningPercent(result.rubric.coverage) }}%</strong>
          </div>
          <t-progress
            :percentage="learningPercent(result.rubric.coverage)"
            :label="false"
            size="small"
            :theme="learningPercent(result.rubric.coverage) >= 70 ? 'success' : 'warning'"
          />
          <div class="rubric-columns">
            <div>
              <h5>{{ t('learningGraph.check.matched') }}</h5>
              <ul v-if="result.rubric.matched_key_points?.length">
                <li v-for="point in result.rubric.matched_key_points" :key="point">
                  <t-icon name="check-circle" />{{ point }}
                </li>
              </ul>
              <p v-else class="rubric-empty">{{ t('learningGraph.check.noneMatched') }}</p>
            </div>
            <div>
              <h5>{{ t('learningGraph.check.missing') }}</h5>
              <ul v-if="result.rubric.missing_key_points?.length" class="missing-list">
                <li v-for="point in result.rubric.missing_key_points" :key="point">
                  <t-icon name="error-circle" />{{ point }}
                </li>
              </ul>
              <p v-else class="rubric-empty">{{ t('learningGraph.check.noneMissing') }}</p>
            </div>
          </div>
          <p v-if="result.rubric.feedback" class="rubric-feedback">{{ result.rubric.feedback }}</p>
        </section>

        <div class="check-footer">
          <t-button variant="outline" @click="dialogVisible = false">
            {{ result ? t('common.close') : t('common.cancel') }}
          </t-button>
          <t-button
            v-if="!result"
            theme="primary"
            :loading="submitting"
            :disabled="!canSubmit"
            @click="emit('submit', session.quiz ? { ...answers } : explanation.trim())"
          >
            {{ t(session.quiz ? 'learningGraph.check.quizSubmit' : 'learningGraph.check.submit') }}
          </t-button>
        </div>
      </div>
      <div v-else class="check-loading-placeholder">
        {{ t('learningGraph.check.loading') }}
      </div>
    </t-loading>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import type { LearningSession, LearningSessionCompleteResult } from '@/types/learning'
import { learningPercent } from './learningGraphVisual'
import { watchLearningSessionIdentity } from './learningSessionIdentity'

const props = defineProps<{
  visible: boolean
  session: LearningSession | null
  result: LearningSessionCompleteResult | null
  loading?: boolean
  submitting?: boolean
}>()

const emit = defineEmits<{
  (event: 'update:visible', visible: boolean): void
  (event: 'submit', explanation: string | Record<string, number>): void
}>()

const { t } = useI18n()
const explanation = ref('')
const answers = ref<Record<string, number>>({})
const canSubmit = computed(() => props.session?.quiz ? props.session.quiz.questions.every(q => Number.isInteger(answers.value[q.id])) : explanation.value.trim().length >= 8)
const remainingSeconds = ref(180)
let timer: ReturnType<typeof setInterval> | null = null

const dialogVisible = computed({
  get: () => props.visible,
  set: (visible: boolean) => emit('update:visible', visible),
})

const material = computed(() => props.session?.material_excerpt || props.session?.source_material || '')
const timerText = computed(() => {
  const minutes = Math.floor(remainingSeconds.value / 60)
  const seconds = String(remainingSeconds.value % 60).padStart(2, '0')
  return `${minutes}:${seconds}`
})

function stopTimer() {
  if (!timer) return
  clearInterval(timer)
  timer = null
}

function startTimer() {
  stopTimer()
  remainingSeconds.value = 180
  timer = setInterval(() => {
    if (remainingSeconds.value <= 0) {
      stopTimer()
      return
    }
    remainingSeconds.value -= 1
  }, 1000)
}

watchLearningSessionIdentity(
  () => props.visible,
  () => props.session?.id,
  (visible) => {
    if (!visible) {
      stopTimer()
      return
    }
    explanation.value = props.session?.response || ''
    answers.value = {}
    startTimer()
  },
)

watch(() => props.result, (result) => {
  if (result) stopTimer()
})

onUnmounted(stopTimer)
</script>

<style scoped lang="less">
.quiz-question { border: 1px solid var(--td-component-stroke); border-radius: 8px; margin: 12px 0; padding: 12px; }
.quiz-option { display: flex; gap: 8px; margin: 8px 0; align-items: baseline; }
.learning-check {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.check-heading,
.check-footer,
.rubric-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.check-node-title {
  color: var(--td-text-color-primary);
  font-size: 18px;
  font-weight: 600;
}

.check-subtitle,
.rubric-empty {
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  margin-top: 4px;
}

.check-timer {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border-radius: 16px;
  padding: 6px 10px;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
  font-variant-numeric: tabular-nums;

  &.expired {
    color: var(--td-warning-color);
    background: var(--td-warning-color-light);
  }
}

.check-section h4,
.rubric-card h5 {
  margin: 0 0 8px;
  color: var(--td-text-color-primary);
  font-size: 13px;
}

.check-material {
  margin: 0;
  padding: 12px;
  border-radius: 8px;
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: 13px;
  line-height: 1.7;
  white-space: pre-wrap;
}

.source-refs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}

.key-point-list {
  margin: 0;
  padding-left: 20px;
  color: var(--td-text-color-secondary);
  font-size: 13px;
  line-height: 1.7;
}

.rubric-card {
  border: 1px solid var(--td-component-stroke);
  border-radius: 10px;
  padding: 14px;
  background: var(--td-bg-color-secondarycontainer);
}

.rubric-header {
  margin-bottom: 8px;
  color: var(--td-text-color-primary);
}

.rubric-columns {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
  margin-top: 14px;

  ul {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    color: var(--td-text-color-secondary);
    font-size: 12px;
    line-height: 1.5;
  }

  .t-icon {
    margin-top: 2px;
    color: var(--td-success-color);
    flex-shrink: 0;
  }

  .missing-list .t-icon {
    color: var(--td-warning-color);
  }
}

.rubric-feedback {
  margin: 12px 0 0;
  color: var(--td-text-color-secondary);
  font-size: 12px;
  line-height: 1.6;
}

.check-footer {
  justify-content: flex-end;
}

.check-loading-placeholder {
  min-height: 180px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--td-text-color-placeholder);
}
</style>
