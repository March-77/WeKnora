export type SandboxClientFrame =
  | { type: 'open'; session_id: string; cols: number; rows: number }
  | { type: 'attach'; session_id: string; terminal_id: string; last_seq: number; last_execution_seq: number; cols: number; rows: number }
  | { type: 'stdin'; terminal_id: string; data: string }
  | { type: 'resize'; terminal_id: string; cols: number; rows: number }
  | { type: 'signal'; terminal_id: string; signal: 'SIGINT' | 'SIGTERM' | 'SIGKILL' | string }
  | { type: 'heartbeat'; terminal_id?: string; last_seq: number; last_execution_seq: number }

export type SandboxServerFrameType =
  | 'open'
  | 'stdout'
  | 'stderr'
  | 'exit'
  | 'heartbeat'
  | 'error'
  | 'execution'

export interface SandboxServerFrame {
  type: SandboxServerFrameType
  seq?: number
  execution_seq?: number
  terminal_id?: string
  data?: string
  message?: string
  code?: string
  exit_code?: number
  signal?: string
  fatal?: boolean
  status?: string
  command?: string
  timestamp?: string
}

export type SandboxTerminalPhase =
  | 'idle'
  | 'ticketing'
  | 'connecting'
  | 'attaching'
  | 'open'
  | 'reconnecting'
  | 'exited'
  | 'error'
  | 'closed'

export interface SandboxTerminalState {
  phase: SandboxTerminalPhase
  terminalId?: string
  lastSeq: number
  lastExecutionSeq: number
  lastHeartbeatAt: number
  reconnectAttempt: number
  exitCode?: number
  exitSignal?: string
  error?: string
  executionStatus?: string
  executionCommand?: string
  replayGap: boolean
}

export interface SandboxFrameReduction {
  state: SandboxTerminalState
  accepted: boolean
  output?: { stream: 'stdout' | 'stderr'; data: string }
}

export function createInitialTerminalState(now = 0): SandboxTerminalState {
  return {
    phase: 'idle',
    lastSeq: 0,
    lastExecutionSeq: 0,
    lastHeartbeatAt: now,
    reconnectAttempt: 0,
    replayGap: false,
  }
}

const SERVER_FRAME_TYPES = new Set<SandboxServerFrameType>([
  'open',
  'stdout',
  'stderr',
  'exit',
  'heartbeat',
  'error',
  'execution',
])

function finiteInteger(value: unknown): number | undefined {
  const number = typeof value === 'string' && value.trim() ? Number(value) : value
  return typeof number === 'number' && Number.isSafeInteger(number) && number >= 0
    ? number
    : undefined
}

export function parseSandboxServerFrame(raw: unknown): SandboxServerFrame | null {
  let candidate: any = raw
  if (typeof raw === 'string') {
    try {
      candidate = JSON.parse(raw)
    } catch {
      return null
    }
  }
  if (!candidate || typeof candidate !== 'object') return null
  const type = String(candidate.type || '') as SandboxServerFrameType
  if (!SERVER_FRAME_TYPES.has(type)) return null
  const payload = candidate.payload && typeof candidate.payload === 'object' ? candidate.payload : {}
  const merged = { ...payload, ...candidate }
  const parsed: SandboxServerFrame = {
    type,
    seq: finiteInteger(merged.seq),
    terminal_id: merged.terminal_id ? String(merged.terminal_id) : undefined,
    data: typeof merged.data === 'string' ? merged.data : undefined,
    message: typeof merged.message === 'string'
      ? merged.message
      : typeof merged.error === 'string'
        ? merged.error
        : typeof merged.reason === 'string'
          ? merged.reason
          : undefined,
    code: typeof merged.code === 'string' ? merged.code : undefined,
    exit_code: finiteInteger(merged.exit_code),
    signal: typeof merged.signal === 'string' ? merged.signal : undefined,
    fatal: typeof merged.fatal === 'boolean' ? merged.fatal : undefined,
    status: typeof merged.status === 'string' ? merged.status : undefined,
    command: typeof merged.command === 'string' ? merged.command : undefined,
    timestamp: typeof merged.timestamp === 'string' ? merged.timestamp : undefined,
  }
  const executionSequence = finiteInteger(merged.execution_seq)
  if (executionSequence !== undefined) parsed.execution_seq = executionSequence
  return parsed
}

function decodeBase64Bytes(value: string): Uint8Array {
  const binary = atob(value)
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index)
  return bytes
}

export function decodeTerminalData(value: string): string {
  if (!value) return ''
  try {
    return new TextDecoder('utf-8', { fatal: false }).decode(decodeBase64Bytes(value))
  } catch {
    return '\uFFFD'
  }
}

export function encodeTerminalData(value: string): string {
  const bytes = new TextEncoder().encode(value)
  let binary = ''
  const chunkSize = 0x8000
  for (let offset = 0; offset < bytes.length; offset += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + chunkSize))
  }
  return btoa(binary)
}

export function reduceTerminalFrame(
  previous: SandboxTerminalState,
  frame: SandboxServerFrame,
  now = Date.now(),
): SandboxFrameReduction {
  if (frame.seq !== undefined && frame.seq <= previous.lastSeq) {
    return { state: previous, accepted: false }
  }
  if (frame.execution_seq !== undefined && frame.execution_seq <= previous.lastExecutionSeq) {
    return { state: previous, accepted: false }
  }

  const next: SandboxTerminalState = {
    ...previous,
    terminalId: frame.terminal_id || previous.terminalId,
    lastSeq: frame.seq ?? previous.lastSeq,
    lastExecutionSeq: frame.execution_seq !== undefined
      ? Math.max(previous.lastExecutionSeq, frame.execution_seq)
      : previous.lastExecutionSeq,
    replayGap:
      previous.replayGap ||
      (frame.seq !== undefined && previous.lastSeq > 0 && frame.seq > previous.lastSeq + 1),
  }

  switch (frame.type) {
    case 'open':
      next.phase = 'open'
      next.reconnectAttempt = 0
      next.error = undefined
      next.exitCode = undefined
      next.exitSignal = undefined
      next.lastHeartbeatAt = now
      break
    case 'heartbeat':
      next.lastHeartbeatAt = now
      if (next.phase === 'attaching' || next.phase === 'connecting' || next.phase === 'reconnecting') {
        next.phase = 'open'
      }
      break
    case 'stdout':
    case 'stderr':
      next.lastHeartbeatAt = now
      if (next.phase !== 'exited' && next.phase !== 'closed') next.phase = 'open'
      return {
        state: next,
        accepted: true,
        output: { stream: frame.type, data: decodeTerminalData(frame.data || '') },
      }
    case 'execution':
      next.executionStatus = frame.status
      next.executionCommand = frame.command
      next.lastHeartbeatAt = now
      break
    case 'exit':
      next.phase = 'exited'
      next.exitCode = frame.exit_code
      next.exitSignal = frame.signal
      next.executionStatus = 'exited'
      break
    case 'error':
      next.error = frame.message || frame.code || 'Sandbox terminal error'
      if (frame.code?.includes('replay_truncated')) next.replayGap = true
      if (frame.fatal !== false) next.phase = 'error'
      break
  }

  return { state: next, accepted: true }
}

export function reconnectDelayMs(attempt: number, random = Math.random()): number {
  const safeAttempt = Math.max(0, Math.min(8, Math.floor(attempt)))
  const base = Math.min(15_000, 500 * 2 ** safeAttempt)
  const jitter = Math.max(0, Math.min(1, random)) * Math.min(1_500, Math.round(base * 0.25))
  return Math.round(base + jitter)
}

function normalizeBasePath(value: string): string {
  const trimmed = (value || '/').trim()
  const withLeading = trimmed.startsWith('/') ? trimmed : `/${trimmed}`
  return `${withLeading.replace(/\/+$/, '')}/`
}

export function resolveSandboxWebSocketUrl(
  rawUrl: string,
  ticket: string,
  appBasePath = '/',
  currentLocation = 'http://localhost/',
): string {
  if (!rawUrl) throw new Error('Missing Sandbox websocket URL')
  const current = new URL(currentLocation)
  const basePath = normalizeBasePath(appBasePath)
  const appBase = new URL(basePath, current.origin)

  let resolved: URL
  if (/^(wss?|https?):\/\//i.test(rawUrl)) {
    resolved = new URL(rawUrl)
  } else if (rawUrl.startsWith('/')) {
    const path = basePath === '/' || rawUrl.startsWith(basePath)
      ? rawUrl
      : `${basePath.replace(/\/$/, '')}${rawUrl}`
    resolved = new URL(path, current.origin)
  } else {
    resolved = new URL(rawUrl, appBase)
  }

  if (resolved.protocol === 'https:') resolved.protocol = 'wss:'
  else if (resolved.protocol === 'http:') resolved.protocol = 'ws:'
  if (resolved.protocol !== 'ws:' && resolved.protocol !== 'wss:') {
    throw new Error(`Unsupported Sandbox websocket protocol: ${resolved.protocol}`)
  }
  resolved.searchParams.set('ticket', ticket)
  return resolved.toString()
}
