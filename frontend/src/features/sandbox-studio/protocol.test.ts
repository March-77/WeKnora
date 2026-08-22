import assert from 'node:assert/strict'
import test from 'node:test'
import {
  createInitialTerminalState,
  decodeTerminalData,
  encodeTerminalData,
  parseSandboxServerFrame,
  reconnectDelayMs,
  reduceTerminalFrame,
  resolveSandboxWebSocketUrl,
} from './protocol'

test('terminal reducer accepts monotonic frames and ignores replay duplicates', () => {
  const initial = { ...createInitialTerminalState(1), phase: 'attaching' as const, lastSeq: 8 }
  const duplicate = reduceTerminalFrame(initial, {
    type: 'stdout',
    seq: 8,
    data: encodeTerminalData('duplicate'),
  }, 2)
  assert.equal(duplicate.accepted, false)
  assert.equal(duplicate.state, initial)

  const fresh = reduceTerminalFrame(initial, {
    type: 'stdout',
    seq: 9,
    terminal_id: 'term-1',
    data: encodeTerminalData('你好'),
  }, 3)
  assert.equal(fresh.accepted, true)
  assert.equal(fresh.output?.data, '你好')
  assert.equal(fresh.state.lastSeq, 9)
  assert.equal(fresh.state.phase, 'open')
  assert.equal(fresh.state.terminalId, 'term-1')
})

test('terminal reducer records gaps, execution status, heartbeat, and exit', () => {
  let state = { ...createInitialTerminalState(0), lastSeq: 2 }
  state = reduceTerminalFrame(state, { type: 'execution', seq: 4, command: 'python demo.py', status: 'running' }, 10).state
  assert.equal(state.replayGap, true)
  assert.equal(state.executionCommand, 'python demo.py')
  state = reduceTerminalFrame(state, { type: 'heartbeat', seq: 5 }, 20).state
  assert.equal(state.lastHeartbeatAt, 20)
  state = reduceTerminalFrame(state, { type: 'exit', seq: 6, exit_code: 137, signal: 'SIGKILL' }, 30).state
  assert.equal(state.phase, 'exited')
  assert.equal(state.exitCode, 137)
  assert.equal(state.exitSignal, 'SIGKILL')
})

test('execution replay has an independent monotonic sequence', () => {
  let state = createInitialTerminalState(0)
  const first = reduceTerminalFrame(state, {
    type: 'stdout', execution_seq: 4, data: encodeTerminalData('skill output'),
  })
  assert.equal(first.accepted, true)
  assert.equal(first.state.lastSeq, 0)
  assert.equal(first.state.lastExecutionSeq, 4)
  state = first.state
  assert.equal(reduceTerminalFrame(state, {
    type: 'stdout', execution_seq: 4, data: encodeTerminalData('duplicate'),
  }).accepted, false)
})

test('frame parser rejects malformed and unknown frames and accepts payload envelopes', () => {
  assert.equal(parseSandboxServerFrame('{'), null)
  assert.equal(parseSandboxServerFrame('{"type":"wat"}'), null)
  assert.deepEqual(parseSandboxServerFrame(JSON.stringify({
    type: 'stdout',
    payload: { seq: '12', terminal_id: 't', data: encodeTerminalData('ok') },
  })), {
    type: 'stdout',
    seq: 12,
    terminal_id: 't',
    data: encodeTerminalData('ok'),
    message: undefined,
    code: undefined,
    exit_code: undefined,
    signal: undefined,
    fatal: undefined,
    status: undefined,
    command: undefined,
    timestamp: undefined,
  })
})

test('utf-8 terminal payloads round-trip without corrupting multibyte text', () => {
  const text = 'Cube → E2B：沙箱输出 🚀\r\n'
  assert.equal(decodeTerminalData(encodeTerminalData(text)), text)
})

test('reconnect backoff is bounded and jitter is deterministic under injection', () => {
  assert.equal(reconnectDelayMs(0, 0), 500)
  assert.equal(reconnectDelayMs(1, 1), 1250)
  assert.equal(reconnectDelayMs(20, 1), 16500)
})

test('websocket URL resolution preserves an application subpath and never exposes JWTs', () => {
  assert.equal(
    resolveSandboxWebSocketUrl('/api/v1/sandbox-studio/ws', 'one-time', '/app/weknora/', 'https://example.com/app/weknora/'),
    'wss://example.com/app/weknora/api/v1/sandbox-studio/ws?ticket=one-time',
  )
  assert.equal(
    resolveSandboxWebSocketUrl('api/v1/ws?transport=websocket', 'abc', '/', 'http://localhost:5173/platform'),
    'ws://localhost:5173/api/v1/ws?transport=websocket&ticket=abc',
  )
})
