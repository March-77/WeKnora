import { computed, markRaw, onBeforeUnmount, shallowRef } from 'vue'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import { createSandboxTerminalTicket } from '@/api/sandbox-studio'
import {
  createInitialTerminalState,
  encodeTerminalData,
  parseSandboxServerFrame,
  reconnectDelayMs,
  reduceTerminalFrame,
  resolveSandboxWebSocketUrl,
  type SandboxClientFrame,
  type SandboxServerFrame,
  type SandboxTerminalState,
} from '@/features/sandbox-studio/protocol'

interface SandboxTerminalOptions {
  sessionId: () => string
  sandboxConfigId?: () => string | undefined
  initialTerminalId?: string
  onFrame?: (frame: SandboxServerFrame, state: SandboxTerminalState) => void
}

const HEARTBEAT_INTERVAL_MS = 15_000
const HEARTBEAT_TIMEOUT_MS = 45_000

function phaseState(
  state: SandboxTerminalState,
  phase: SandboxTerminalState['phase'],
  patch: Partial<SandboxTerminalState> = {},
): SandboxTerminalState {
  return { ...state, phase, ...patch }
}

function terminalTheme() {
  const css = getComputedStyle(document.documentElement)
  return {
    background: css.getPropertyValue('--td-bg-color-container').trim() || '#ffffff',
    foreground: css.getPropertyValue('--td-text-color-primary').trim() || '#1f2329',
    cursor: css.getPropertyValue('--td-brand-color').trim() || '#0052d9',
    selectionBackground: 'rgba(0, 82, 217, 0.25)',
    black: '#1f2329',
    red: '#d54941',
    green: '#2ba471',
    yellow: '#e37318',
    blue: '#0052d9',
    magenta: '#8b5cf6',
    cyan: '#0594a8',
    white: '#f3f3f3',
    brightBlack: '#7b7f86',
  }
}

export function useSandboxTerminal(options: SandboxTerminalOptions) {
  const state = shallowRef<SandboxTerminalState>({
    ...createInitialTerminalState(Date.now()),
    terminalId: options.initialTerminalId,
  })
  const terminal = shallowRef<Terminal | null>(null)
  const fitAddon = shallowRef<FitAddon | null>(null)

  let socket: WebSocket | null = null
  let targetElement: HTMLElement | null = null
  let resizeObserver: ResizeObserver | null = null
  let themeObserver: MutationObserver | null = null
  let heartbeatTimer: number | undefined
  let reconnectTimer: number | undefined
  let fitFrame: number | undefined
  let connectionGeneration = 0
  let explicitlyClosed = false
  let outputQueue = ''
  let outputFrame: number | undefined

  const connected = computed(() => state.value.phase === 'open')

  function send(frame: SandboxClientFrame): boolean {
    if (!socket || socket.readyState !== WebSocket.OPEN) return false
    socket.send(JSON.stringify(frame))
    return true
  }

  function flushOutput(): void {
    outputFrame = undefined
    if (!outputQueue || !terminal.value) return
    const chunk = outputQueue
    outputQueue = ''
    terminal.value.write(chunk)
  }

  function queueOutput(value: string): void {
    if (!value) return
    outputQueue += value
    if (outputQueue.length > 256 * 1024) flushOutput()
    if (outputFrame === undefined) outputFrame = window.requestAnimationFrame(flushOutput)
  }

  function stopTimers(): void {
    if (heartbeatTimer !== undefined) window.clearInterval(heartbeatTimer)
    if (reconnectTimer !== undefined) window.clearTimeout(reconnectTimer)
    heartbeatTimer = undefined
    reconnectTimer = undefined
  }

  function currentDimensions(): { cols: number; rows: number } {
    return {
      cols: Math.max(2, terminal.value?.cols || 80),
      rows: Math.max(1, terminal.value?.rows || 24),
    }
  }

  function sendResize(): void {
    const terminalId = state.value.terminalId
    if (!terminalId || !connected.value) return
    send({ type: 'resize', terminal_id: terminalId, ...currentDimensions() })
  }

  function fit(): void {
    if (!fitAddon.value || !targetElement || !targetElement.isConnected) return
    if (fitFrame !== undefined) window.cancelAnimationFrame(fitFrame)
    fitFrame = window.requestAnimationFrame(() => {
      fitFrame = undefined
      try {
        fitAddon.value?.fit()
        sendResize()
      } catch {
        // Layout can transiently be 0px while a pane is hidden or animating.
      }
    })
  }

  function startHeartbeat(): void {
    if (heartbeatTimer !== undefined) window.clearInterval(heartbeatTimer)
    heartbeatTimer = window.setInterval(() => {
      if (!socket || socket.readyState !== WebSocket.OPEN) return
      if (Date.now() - state.value.lastHeartbeatAt > HEARTBEAT_TIMEOUT_MS) {
        socket.close(4000, 'heartbeat timeout')
        return
      }
      send({
        type: 'heartbeat', terminal_id: state.value.terminalId,
        last_seq: state.value.lastSeq, last_execution_seq: state.value.lastExecutionSeq,
      })
    }, HEARTBEAT_INTERVAL_MS)
  }

  function scheduleReconnect(message?: string): void {
    if (explicitlyClosed || state.value.phase === 'exited' || state.value.phase === 'closed') return
    if (reconnectTimer !== undefined) return
    const attempt = state.value.reconnectAttempt + 1
    state.value = phaseState(state.value, 'reconnecting', {
      reconnectAttempt: attempt,
      error: message || state.value.error,
    })
    reconnectTimer = window.setTimeout(() => {
      reconnectTimer = undefined
      void connect()
    }, reconnectDelayMs(attempt - 1))
  }

  function handleFrame(frame: SandboxServerFrame): void {
    const reduced = reduceTerminalFrame(state.value, frame)
    if (!reduced.accepted) return
    state.value = reduced.state
    if (reduced.output) queueOutput(reduced.output.data)
    if (frame.type === 'open') {
      startHeartbeat()
      fit()
      terminal.value?.focus()
    } else if (frame.type === 'exit') {
      stopTimers()
    }
    options.onFrame?.(frame, state.value)
  }

  async function connect(): Promise<void> {
    const sessionId = options.sessionId().trim()
    if (!sessionId || explicitlyClosed) return
    const generation = ++connectionGeneration
    if (reconnectTimer !== undefined) {
      window.clearTimeout(reconnectTimer)
      reconnectTimer = undefined
    }
    socket?.close(1000, 'superseded')
    socket = null
    state.value = phaseState(
      state.value,
      state.value.terminalId ? 'attaching' : 'ticketing',
      { error: undefined },
    )

    try {
      const ticket = await createSandboxTerminalTicket(sessionId, {
        sandbox_config_id: options.sandboxConfigId?.(),
        terminal_id: state.value.terminalId,
      })
      if (generation !== connectionGeneration || explicitlyClosed) return
      if (ticket.terminal_id && !state.value.terminalId) {
        state.value = { ...state.value, terminalId: ticket.terminal_id }
      }
      const url = resolveSandboxWebSocketUrl(
        ticket.websocket_url,
        ticket.ticket,
        import.meta.env.BASE_URL || '/',
        window.location.href,
      )
      state.value = phaseState(state.value, state.value.terminalId ? 'attaching' : 'connecting')
      const nextSocket = new WebSocket(url)
      socket = nextSocket

      nextSocket.addEventListener('open', () => {
        if (generation !== connectionGeneration || explicitlyClosed) {
          nextSocket.close(1000, 'stale connection')
          return
        }
        const dimensions = currentDimensions()
        const terminalId = state.value.terminalId
        if (terminalId) {
          send({
            type: 'attach',
            session_id: sessionId,
            terminal_id: terminalId,
            last_seq: state.value.lastSeq,
            last_execution_seq: state.value.lastExecutionSeq,
            ...dimensions,
          })
        } else {
          send({ type: 'open', session_id: sessionId, ...dimensions })
        }
        // Attach has no separate acknowledgement when replay is already
        // caught up. An immediate heartbeat confirms the restored stream
        // without leaving the UI in "attaching" for a full ticker interval.
        window.setTimeout(() => {
          if (generation === connectionGeneration && nextSocket.readyState === WebSocket.OPEN) {
            send({
              type: 'heartbeat', terminal_id: state.value.terminalId,
              last_seq: state.value.lastSeq, last_execution_seq: state.value.lastExecutionSeq,
            })
          }
        }, 0)
        state.value = phaseState(state.value, terminalId ? 'attaching' : 'connecting', {
          lastHeartbeatAt: Date.now(),
        })
        startHeartbeat()
      })

      nextSocket.addEventListener('message', (event) => {
        if (generation !== connectionGeneration) return
        const frame = parseSandboxServerFrame(event.data)
        if (frame) handleFrame(frame)
      })

      nextSocket.addEventListener('error', () => {
        if (generation !== connectionGeneration) return
        state.value = { ...state.value, error: 'WebSocket connection failed' }
      })

      nextSocket.addEventListener('close', (event) => {
        if (socket === nextSocket) socket = null
        if (generation !== connectionGeneration || explicitlyClosed) return
        if (state.value.phase === 'exited' || state.value.phase === 'error') return
        scheduleReconnect(event.reason || 'Sandbox terminal disconnected')
      })
    } catch (error: any) {
      if (generation !== connectionGeneration || explicitlyClosed) return
      scheduleReconnect(error?.message || 'Unable to open Sandbox terminal')
    }
  }

  function mount(element: HTMLElement): void {
    targetElement = element
    if (terminal.value) return
    const nextTerminal = markRaw(new Terminal({
      cursorBlink: true,
      convertEol: true,
      scrollback: 5_000,
      fontFamily: getComputedStyle(document.documentElement)
        .getPropertyValue('--app-font-family-mono')
        .trim() || 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 13,
      lineHeight: 1.25,
      allowProposedApi: false,
      theme: terminalTheme(),
    }))
    const nextFitAddon = markRaw(new FitAddon())
    nextTerminal.loadAddon(nextFitAddon)
    nextTerminal.open(element)
    nextTerminal.attachCustomKeyEventHandler((event) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'c' && nextTerminal.hasSelection()) {
        return false
      }
      return true
    })
    nextTerminal.onData((data) => {
      const terminalId = state.value.terminalId
      if (!terminalId) return
      send({ type: 'stdin', terminal_id: terminalId, data: encodeTerminalData(data) })
    })
    nextTerminal.onResize(({ cols, rows }) => {
      const terminalId = state.value.terminalId
      if (!terminalId || !connected.value) return
      send({ type: 'resize', terminal_id: terminalId, cols, rows })
    })
    terminal.value = nextTerminal
    fitAddon.value = nextFitAddon
    resizeObserver = new ResizeObserver(fit)
    resizeObserver.observe(element)
    themeObserver = new MutationObserver(() => {
      if (terminal.value) terminal.value.options.theme = terminalTheme()
    })
    themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['theme-mode', 'style'] })
    fit()
    void connect()
  }

  function focus(): void {
    terminal.value?.focus()
  }

  function clear(): void {
    terminal.value?.clear()
  }

  function signal(signalName: 'SIGINT' | 'SIGTERM' | 'SIGKILL' | string): boolean {
    const terminalId = state.value.terminalId
    return terminalId ? send({ type: 'signal', terminal_id: terminalId, signal: signalName }) : false
  }

  function reconnect(): void {
    explicitlyClosed = false
    stopTimers()
    socket?.close(1000, 'manual reconnect')
    socket = null
    void connect()
  }

  function restart(): void {
    explicitlyClosed = false
    stopTimers()
    connectionGeneration += 1
    socket?.close(1000, 'new terminal')
    socket = null
    state.value = createInitialTerminalState(Date.now())
    terminal.value?.reset()
    void connect()
  }

  function dispose(): void {
    explicitlyClosed = true
    connectionGeneration += 1
    stopTimers()
    if (fitFrame !== undefined) window.cancelAnimationFrame(fitFrame)
    if (outputFrame !== undefined) window.cancelAnimationFrame(outputFrame)
    fitFrame = undefined
    outputFrame = undefined
    outputQueue = ''
    resizeObserver?.disconnect()
    themeObserver?.disconnect()
    resizeObserver = null
    themeObserver = null
    socket?.close(1000, 'view closed')
    socket = null
    terminal.value?.dispose()
    terminal.value = null
    fitAddon.value = null
    targetElement = null
    state.value = phaseState(state.value, 'closed')
  }

  onBeforeUnmount(dispose)

  return {
    state,
    connected,
    mount,
    fit,
    focus,
    clear,
    signal,
    reconnect,
    restart,
    dispose,
  }
}
