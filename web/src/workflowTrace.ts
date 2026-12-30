import type { TaskTraceSnapshot } from './executorApi'
import type { WorkflowRun } from './workflow'

export function traceSelection(run: WorkflowRun | null | undefined, selectedTaskId: string) {
  let awaitingTask = false
  const steps = (run?.steps ?? []).flatMap((step) => {
    const pending = step.status === 'QUEUED' || step.status === 'RUNNING' || step.status === 'CANCELLING'
    // An artifact on a rerun may still belong to the previous attempt.
    const taskId = step.taskId || (!pending && step.artifactId)
    if (pending && !taskId) awaitingTask = true
    return taskId ? [{ ...step, taskId, pending }] : []
  })
  const selected = steps.find((step) => step.taskId === selectedTaskId)
  const current = selected ?? steps.find((step) => step.pending) ?? (awaitingTask ? undefined : steps.at(-1))
  return { steps, selected, current }
}

const kinds = ['session_init', 'tool_call', 'tool_result', 'peer_critic', 'gate_repair', 'usage_done'] as const
const engines = ['claude-cli', 'codex-cli', 'direct-http', 'mock']
const tools = [
  'command_execution', 'file_change', 'web_search', 'consult_peer_reviewer', 'MCP',
  'Read', 'Write', 'Edit', 'MultiEdit', 'Bash', 'Glob', 'Grep', 'WebSearch', 'WebFetch', 'TodoWrite',
]

export const traceLimit = 500

export type TraceItem = {
  seq: number
  kind: typeof kinds[number]
  engine?: string
  toolName?: string
  time?: number
  turn?: number
  durationMs?: number
  exitCode?: number
  failed: boolean
  inputTokens?: number
  cachedTokens?: number
  outputTokens?: number
}

function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

function integer(value: unknown) {
  return typeof value === 'number' && Number.isSafeInteger(value) ? value : undefined
}

function count(value: unknown) {
  const n = integer(value)
  return n !== undefined && n >= 0 ? n : undefined
}

// The same projection handles live frames and historical logs. Never retain
// free-form text, tool arguments/results or session identifiers in React state.
export function traceFrame(raw: unknown, taskId: string): { seq: number; item?: TraceItem } | undefined {
  if (!record(raw) || raw.taskId !== taskId || !record(raw.event)) return
  const seq = count(raw.seq)
  const event = raw.event
  if (!seq || typeof event.kind !== 'string') return
  const kind = kinds.find((name) => name === event.kind)
  if (!kind) return { seq } // Hidden events still occupy a sequence number.
  const time = typeof event.timestamp === 'string' ? Date.parse(event.timestamp) : NaN
  const exitCode = integer(event.exitCode)
  const toolName = typeof event.toolName === 'string' && event.toolName.startsWith('mcp__')
    ? 'MCP' : tools.find((name) => name === event.toolName)
  return { seq, item: {
    seq, kind, toolName, exitCode,
    engine: engines.find((name) => name === raw.engine),
    time: Number.isFinite(time) && time > 0 ? time : undefined,
    turn: count(event.turnNumber) ?? count(event.repairRound),
    durationMs: count(event.durationMs),
    failed: event.isError === true || (exitCode !== undefined && exitCode !== 0),
    inputTokens: count(event.inputTokens),
    cachedTokens: count(event.cachedTokens),
    outputTokens: count(event.outputTokens),
  } }
}

export type TracePhase = 'loading' | 'waiting' | 'connecting' | 'live' | 'reconnecting' | 'polling' | 'inactive' | 'error'
export type TraceView = { phase: TracePhase; items: TraceItem[] }

type TraceSource = {
  projectId: string
  taskId: string
  pending: boolean
  read: (signal: AbortSignal) => Promise<TaskTraceSnapshot>
  connect?: (url: string) => EventSource
}

// Each subscription owns one request, stream or retry timer at a time. The
// backend replays the last 500 events on every SSE connection and can drop
// frames for a slow subscriber. Resnapshot on gaps, disconnects and completion.
export function watchTaskTrace(source: TraceSource, publish: (view: TraceView) => void) {
  const { projectId, taskId, pending, read, connect } = source
  const url = `/api/v1/projects/${encodeURIComponent(projectId)}/tasks/${encodeURIComponent(taskId)}/trace?stream=1`
  let stopped = false
  let stream: EventSource | undefined
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let readFailures = 0
  let streamFailures = 0
  let latestSeq = 0
  let items: TraceItem[] = []

  function display(phase: TracePhase) {
    publish({ phase, items })
  }

  function disconnect() {
    clearTimeout(timer)
    const old = stream
    stream = undefined
    old?.close()
  }

  function retry(phase: 'waiting' | 'reconnecting' | 'polling', delay = 2000) {
    disconnect()
    display(phase)
    timer = setTimeout(refresh, delay)
  }

  function subscribe() {
    if (!connect || streamFailures >= 2) return retry('polling')
    display('connecting')
    let current: EventSource
    try {
      current = connect(url)
    } catch {
      streamFailures = 2
      return retry('polling')
    }
    stream = current
    const reconnect = () => {
      if (current !== stream) return
      streamFailures++
      retry('reconnecting')
    }
    timer = setTimeout(reconnect, 15000)
    current.onopen = () => {
      if (current !== stream) return
      clearTimeout(timer)
      display('live')
    }
    current.onerror = reconnect
    current.addEventListener('trace', (event) => {
      if (current !== stream) return
      let frame
      try {
        frame = traceFrame(JSON.parse((event as MessageEvent<string>).data), taskId)
      } catch {
        return reconnect()
      }
      if (!frame || frame.seq <= latestSeq) return
      if (frame.seq !== latestSeq + 1) return reconnect()
      streamFailures = 0
      latestSeq = frame.seq
      if (!frame.item) return
      items = [frame.item, ...items.slice(0, traceLimit - 1)]
      display('live')
    })
    current.addEventListener('done', () => {
      if (current !== stream) return
      disconnect()
      display('loading')
      void refresh()
    })
  }

  async function refresh() {
    if (stopped) return
    const controller = new AbortController()
    request = controller
    timer = setTimeout(() => controller.abort(), 15000)
    let snapshot: TaskTraceSnapshot
    try {
      snapshot = await read(controller.signal)
    } catch (error) {
      if (stopped) return
      clearTimeout(timer)
      const status = record(error) ? integer(error.status) : undefined
      const transient = !status || status === 408 || status === 429 || status >= 500
      if (transient && ++readFailures <= 3) return retry('reconnecting', 1000 * 2 ** (readFailures - 1))
      return display('error')
    }
    if (stopped) return
    clearTimeout(timer)
    readFailures = 0
    if (snapshot.projectId !== projectId || snapshot.taskId !== taskId) return display('error')
    const merged = new Map(items.map((item) => [item.seq, item]))
    for (const raw of snapshot.events) {
      const frame = traceFrame(raw, taskId)
      if (!frame) continue
      latestSeq = Math.max(latestSeq, frame.seq)
      if (frame.item && !merged.has(frame.seq)) merged.set(frame.seq, frame.item)
    }
    items = [...merged.values()].sort((a, b) => b.seq - a.seq).slice(0, traceLimit)
    if (snapshot.active) return subscribe()
    if (pending && !latestSeq) return retry('waiting')
    display('inactive')
  }

  display('loading')
  void refresh()
  return () => {
    stopped = true
    disconnect()
    request?.abort()
  }
}
