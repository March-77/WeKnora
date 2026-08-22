<template>
  <section
    class="sandbox-terminal"
    data-sandbox-terminal
    @keydown.stop
    @keyup.stop
    @click="focus"
  >
    <header class="sandbox-terminal__toolbar" @click.stop>
      <div class="sandbox-terminal__status">
        <span class="sandbox-terminal__status-dot" :class="`is-${state.phase}`" />
        <span>{{ statusLabel }}</span>
        <span v-if="state.terminalId" class="sandbox-terminal__id" :title="state.terminalId">
          {{ shortTerminalId }}
        </span>
        <t-tag v-if="state.executionStatus" size="small" variant="light">
          {{ state.executionStatus }}
        </t-tag>
      </div>
      <div class="sandbox-terminal__actions">
        <t-tooltip :content="t('sandboxStudio.terminal.interrupt')">
          <t-button size="small" variant="text" shape="square" :disabled="!connected" @click="signal('SIGINT')">
            <template #icon><t-icon name="stop-circle" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip :content="t('sandboxStudio.terminal.terminate')">
          <t-button size="small" variant="text" shape="square" :disabled="!connected" @click="signal('SIGTERM')">
            <template #icon><t-icon name="poweroff" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip :content="t('sandboxStudio.terminal.clear')">
          <t-button size="small" variant="text" shape="square" @click="clear">
            <template #icon><t-icon name="clear" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip :content="t('sandboxStudio.terminal.reconnect')">
          <t-button size="small" variant="text" shape="square" @click="reconnect">
            <template #icon><t-icon name="refresh" /></template>
          </t-button>
        </t-tooltip>
      </div>
    </header>

    <div v-if="state.replayGap" class="sandbox-terminal__notice">
      <t-icon name="error-circle" />
      {{ t('sandboxStudio.terminal.replayGap') }}
    </div>
    <div ref="terminalElement" class="sandbox-terminal__viewport" />
    <div v-if="showConnectionOverlay" class="sandbox-terminal__overlay">
      <t-loading v-if="state.phase !== 'error'" size="small" />
      <t-icon v-else name="error-circle" />
      <span>{{ state.error || statusLabel }}</span>
      <t-button v-if="state.phase === 'error' || state.phase === 'exited'" size="small" @click="restart">
        {{ t('sandboxStudio.terminal.newTerminal') }}
      </t-button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import '@xterm/xterm/css/xterm.css'
import { useSandboxTerminal } from '@/composables/useSandboxTerminal'
import type { SandboxServerFrame, SandboxTerminalState } from '@/features/sandbox-studio/protocol'

const props = defineProps<{
  sessionId: string
  sandboxConfigId?: string
}>()

const emit = defineEmits<{
  stateChange: [state: SandboxTerminalState]
  activity: [frame: SandboxServerFrame]
}>()

const { t } = useI18n()
const terminalElement = ref<HTMLElement | null>(null)
const terminalController = useSandboxTerminal({
  sessionId: () => props.sessionId,
  sandboxConfigId: () => props.sandboxConfigId,
  onFrame: (frame) => emit('activity', frame),
})

const { state, connected, mount, focus, clear, signal, reconnect, restart, fit } = terminalController

const statusLabel = computed(() => t(`sandboxStudio.terminal.status.${state.value.phase}`))
const shortTerminalId = computed(() => {
  const value = state.value.terminalId || ''
  return value.length > 14 ? `${value.slice(0, 6)}…${value.slice(-5)}` : value
})
const showConnectionOverlay = computed(() =>
  ['ticketing', 'connecting', 'attaching', 'reconnecting', 'exited', 'error'].includes(state.value.phase),
)

watch(state, (value) => emit('stateChange', value), { immediate: true })
watch(
  () => [props.sessionId, props.sandboxConfigId],
  (value, previous) => {
    if (!previous || value[0] === previous[0] && value[1] === previous[1]) return
    restart()
  },
)

onMounted(() => {
  if (terminalElement.value) mount(terminalElement.value)
})

defineExpose({ fit, focus, signal, restart })
</script>

<style scoped lang="less">
.sandbox-terminal {
  position: relative;
  display: flex;
  flex: 1;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  background: var(--td-bg-color-container);
  outline: none;
}

.sandbox-terminal__toolbar {
  display: flex;
  min-height: 36px;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 8px 0 12px;
  border-bottom: 1px solid var(--td-component-stroke);
  color: var(--td-text-color-secondary);
  font-size: 12px;
}

.sandbox-terminal__status,
.sandbox-terminal__actions {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
}

.sandbox-terminal__status-dot {
  width: 7px;
  height: 7px;
  flex: 0 0 auto;
  border-radius: 50%;
  background: var(--td-text-color-disabled);

  &.is-open { background: var(--td-success-color); box-shadow: 0 0 0 3px var(--td-success-color-1); }
  &.is-error,
  &.is-exited { background: var(--td-error-color); }
  &.is-connecting,
  &.is-attaching,
  &.is-ticketing,
  &.is-reconnecting { background: var(--td-warning-color); }
}

.sandbox-terminal__id {
  overflow: hidden;
  max-width: 150px;
  padding-left: 7px;
  border-left: 1px solid var(--td-component-stroke);
  color: var(--td-text-color-placeholder);
  font-family: var(--app-font-family-mono, monospace);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sandbox-terminal__notice {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-bottom: 1px solid var(--td-warning-color-3);
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-8);
  font-size: 12px;
}

.sandbox-terminal__viewport {
  flex: 1;
  min-width: 0;
  min-height: 0;
  padding: 8px 4px 4px 10px;
  overflow: hidden;

  :deep(.xterm),
  :deep(.xterm-viewport) {
    height: 100%;
  }
}

.sandbox-terminal__overlay {
  position: absolute;
  inset: 37px 0 0;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  padding: 20px;
  background: color-mix(in srgb, var(--td-bg-color-container) 82%, transparent);
  color: var(--td-text-color-secondary);
  text-align: center;
  backdrop-filter: blur(2px);
}
</style>
