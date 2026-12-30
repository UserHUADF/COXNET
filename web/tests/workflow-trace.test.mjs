import assert from 'node:assert/strict'
import test from 'node:test'
import { traceFrame, traceLimit, traceSelection, watchTaskTrace } from '../src/workflowTrace.ts'

const projectId = 'p & a'
const taskId = 'task 1'
const entry = (seq, event = {}, fields = {}) => ({
  seq, taskId, ...fields, event: { kind: 'tool_call', toolName: 'Read', ...event },
})
const snapshot = (events = [], active = true) => ({ projectId, taskId, events, active })

function observe(t, snapshots, overrides = {}) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const views = []
  const streams = []
  const signals = []
  const stop = watchTaskTrace({
    projectId, taskId, pending: false,
    read: async (signal) => {
      signals.push(signal)
      const result = snapshots.shift()
      if (result instanceof Error) throw result
      return result
    },
    connect: (url) => {
      const stream = Object.assign(new EventTarget(), {
        url, closed: false,
        close() { this.closed = true },
        trace(data) { this.dispatchEvent(new MessageEvent('trace', { data: JSON.stringify(data) })) },
        done() { this.dispatchEvent(new Event('done')) },
      })
      streams.push(stream)
      return stream
    },
    ...overrides,
  }, (view) => views.push(view))
  t.after(stop)
  return {
    stop, streams, signals,
    last: () => views.at(-1),
    tick: async (ms = 0) => {
      t.mock.timers.tick(ms)
      await Promise.resolve()
      return views.at(-1)
    },
  }
}

test('current task follows the live attempt, honors manual selection and cannot inherit a previous artifact', () => {
  const completed = { key: 'old', status: 'SUCCEEDED', artifactId: 'legacy' }
  const active = { key: 'write', status: 'RUNNING', taskId, artifactId: 'previous-attempt' }
  const run = { steps: [completed, active] }
  assert.equal(traceSelection(run, '').current.taskId, taskId)
  assert.equal(traceSelection(run, 'legacy').current.taskId, 'legacy')
  assert.equal(traceSelection(run, 'removed-task').current.taskId, taskId)
  assert.equal(traceSelection({ steps: [completed] }, '').current.taskId, 'legacy')
  for (const status of ['QUEUED', 'RUNNING', 'CANCELLING']) {
    const waiting = { steps: [completed, { ...active, status, taskId: undefined }] }
    assert.equal(traceSelection(waiting, '').current, undefined)
    assert.equal(traceSelection(waiting, 'legacy').current.taskId, 'legacy')
  }
})

test('untrusted events yield only valid, bounded execution metadata', () => {
  for (const invalid of [null, {}, entry(0), entry(1.1), entry('2'), entry(-1), entry(1, {}, { taskId: 'other' })]) {
    assert.equal(traceFrame(invalid, taskId), undefined)
  }
  for (const kind of ['thinking', 'text_delta', 'assistant_text', 'unknown', '__proto__']) {
    assert.deepEqual(traceFrame(entry(1, { kind, text: 'private' }), taskId), { seq: 1 })
  }
  const { item } = traceFrame(entry(7, {
    kind: 'tool_result', toolName: 'mcp__private__tool', exitCode: 2, turnNumber: 3,
    text: 'private', timestamp: 'private', sessionId: 'private', model: 'private',
    toolInput: 'private', toolOutput: 'private', toolResult: 'private',
    inputTokens: -4, durationMs: 55, cachedTokens: 'private',
  }, { engine: 'private' }), taskId)
  assert.doesNotMatch(JSON.stringify(item), /private/)
  assert.equal(item.failed, true)
  assert.equal(item.toolName, 'MCP')
  assert.equal(traceFrame(entry(8, { toolName: 'MCP' }), taskId).item.toolName, 'MCP')
  assert.equal(item.turn, 3)
  assert.equal(item.durationMs, 55)
  assert.equal(item.inputTokens, undefined)
  assert.equal(traceFrame(entry(8, { kind: 'gate_repair', repairRound: 2 }), taskId).item.turn, 2)
})

test('SSE replay skips duplicates and stale frames, then reconciles the persisted snapshot after done', async (t) => {
  const watch = observe(t, [
    snapshot([entry(2), entry(1), entry(2)]),
    snapshot([entry(4), entry(5)], false),
  ])
  assert.equal(watch.last().phase, 'loading')
  assert.equal((await watch.tick()).phase, 'connecting')
  const [stream] = watch.streams
  assert.equal(stream.url, '/api/v1/projects/p%20%26%20a/tasks/task%201/trace?stream=1')
  stream.onopen()
  assert.equal(watch.last().phase, 'live')
  stream.trace(entry(2))
  stream.trace(entry(3, {}, { taskId: 'another task' }))
  stream.trace(entry(3, { kind: 'thinking', text: 'private' }))
  stream.trace(entry(4))
  stream.trace(entry(1))
  assert.deepEqual(watch.last().items.map((item) => item.seq), [4, 2, 1])
  stream.done()
  stream.onerror()
  stream.trace(entry(5, { kind: 'gate_repair' }))
  assert.equal(stream.closed, true)
  assert.equal((await watch.tick()).phase, 'inactive')
  assert.deepEqual(watch.last().items.map((item) => item.seq), [5, 4, 2, 1])
  assert.equal(watch.last().items[0].kind, 'tool_call')
  await watch.tick(30000)
  assert.equal(watch.signals.length, 2)
})

test('a sequence gap resyncs; a stale connection cannot update a replacement or a closed drawer', async (t) => {
  const watch = observe(t, [snapshot([entry(1)]), snapshot([entry(1), entry(2), entry(3)])])
  await watch.tick()
  const [old] = watch.streams
  old.onopen()
  old.trace(entry(3))
  assert.equal(old.closed, true)
  assert.equal(watch.last().phase, 'reconnecting')
  assert.equal((await watch.tick(2000)).phase, 'connecting')
  const fresh = watch.streams[1]
  fresh.onopen()
  old.onerror()
  old.done()
  old.trace(entry(4))
  assert.deepEqual(watch.last().items.map((item) => item.seq), [3, 2, 1])
  const before = watch.last()
  watch.stop()
  fresh.trace(entry(4))
  fresh.onerror()
  fresh.done()
  await watch.tick(30000)
  assert.equal(watch.last(), before)
  assert.equal(fresh.closed, true)
  assert.equal(watch.signals.length, 2)
})

test('active traces poll without SSE; empty starting tasks wait and stop polling after completion', async (t) => {
  const watch = observe(t, [
    snapshot([], false), snapshot([]), snapshot([entry(1)], false),
  ], { connect: undefined, pending: true })
  assert.equal((await watch.tick()).phase, 'waiting')
  assert.equal((await watch.tick(2000)).phase, 'polling')
  assert.equal((await watch.tick(2000)).phase, 'inactive')
  assert.equal(watch.last().items.length, 1)
  await watch.tick(30000)
  assert.equal(watch.signals.length, 3)
})

test('an SSE connection timeout and a repeated failure fall back to polling', async (t) => {
  const watch = observe(t, [snapshot(), snapshot(), snapshot()])
  await watch.tick()
  assert.equal((await watch.tick(15000)).phase, 'reconnecting')
  assert.equal(watch.streams[0].closed, true)
  await watch.tick(2000)
  watch.streams[1].onerror()
  assert.equal((await watch.tick(2000)).phase, 'polling')
  assert.equal(watch.streams.length, 2)
})

test('transient failures back off and clear on recovery; permanent failures wait for manual retry', async (t) => {
  const watch = observe(t, [new Error(), new Error(), snapshot(), Object.assign(new Error(), { status: 403 })])
  assert.equal((await watch.tick()).phase, 'reconnecting')
  assert.equal((await watch.tick(1000)).phase, 'reconnecting')
  assert.equal((await watch.tick(2000)).phase, 'connecting')
  watch.streams[0].onerror()
  assert.equal((await watch.tick(2000)).phase, 'error')
  await watch.tick(30000)
  assert.equal(watch.signals.length, 4)
})

for (const key of ['projectId', 'taskId']) {
  test(`mismatched ${key} snapshots are never displayed`, async (t) => {
    const watch = observe(t, [{ ...snapshot([entry(1)]), [key]: 'other' }])
    assert.deepEqual(await watch.tick(), { phase: 'error', items: [] })
    assert.equal(watch.streams.length, 0)
  })
}

test('late HTTP responses cannot publish after changing scope', async (t) => {
  const watch = observe(t, [snapshot([entry(1)])])
  watch.stop()
  assert.equal(watch.signals[0].aborted, true)
  assert.deepEqual(await watch.tick(), { phase: 'loading', items: [] })
  assert.equal(watch.streams.length, 0)
})

test('history and live updates keep a bounded, newest-first event window', async (t) => {
  const events = Array.from({ length: traceLimit * 2 }, (_, index) => entry(index + 1))
  const watch = observe(t, [snapshot(events)])
  await watch.tick()
  watch.streams[0].onopen()
  watch.streams[0].trace(entry(events.length + 1))
  assert.equal(watch.last().items.length, traceLimit)
  assert.equal(watch.last().items[0].seq, events.length + 1)
  assert.equal(watch.last().items.at(-1).seq, traceLimit + 2)
})
