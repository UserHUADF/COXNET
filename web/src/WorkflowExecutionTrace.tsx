import { useEffect, useId, useState } from 'react'
import { readTaskTrace } from './executorApi'
import { useLocale, workflowStepStatusLabel, workflowStepTitle } from './i18n'
import type { WorkflowRun } from './workflow'
import { traceLimit, traceSelection, watchTaskTrace } from './workflowTrace'
import type { TraceItem, TracePhase, TraceView } from './workflowTrace'

const phaseLabels: Record<TracePhase, [string, string]> = {
  loading: ['正在核对轨迹…', 'Checking trace…'],
  waiting: ['等待步骤产生执行记录…', 'Waiting for execution events…'],
  connecting: ['正在连接实时轨迹…', 'Connecting to the live trace…'],
  live: ['实时连接已建立', 'Live trace connected'],
  reconnecting: ['连接中断，正在重新获取轨迹…', 'Connection interrupted. Retrying…'],
  polling: ['实时连接不可用，正在定时刷新', 'Live connection unavailable. Refreshing periodically.'],
  inactive: ['暂无实时连接', 'No active stream'],
  error: ['无法更新轨迹，已有记录可能不完整。', 'Trace update failed. Events shown may be incomplete.'],
}

const eventLabels: Record<TraceItem['kind'], [string, string]> = {
  session_init: ['会话启动', 'Session started'],
  tool_call: ['调用工具', 'Tool call'],
  tool_result: ['工具回执', 'Tool result'],
  peer_critic: ['同行互审', 'Peer review'],
  gate_repair: ['门禁修复', 'Gate repair'],
  usage_done: ['执行用量', 'Usage'],
}

function TaskTrace({ projectId, taskId, pending }: { projectId: string; taskId: string; pending: boolean }) {
  const locale = useLocale()
  const en = locale === 'en'
  const [attempt, setAttempt] = useState(0)
  const [{ phase, items }, setView] = useState<TraceView>({ phase: 'loading', items: [] })
  useEffect(() => watchTaskTrace({
    projectId, taskId, pending,
    read: (signal) => readTaskTrace(projectId, taskId, signal),
    connect: typeof EventSource === 'undefined' ? undefined : (url) => new EventSource(url),
  }, setView), [projectId, taskId, pending, attempt])

  const clock = new Intl.DateTimeFormat(locale, { timeStyle: 'medium' })
  const label = phaseLabels[phase][en ? 1 : 0]
  return <>
    <div className="workflow-trace-toolbar">
      <span className="workflow-trace-state" data-phase={phase} role={phase === 'error' ? 'alert' : 'status'}>
        {label}
      </span>
      {phase !== 'loading' && phase !== 'connecting' && phase !== 'live' &&
        <button className="button outline workflow-refresh" type="button" onClick={() => setAttempt((n) => n + 1)}>
          {en ? 'Refresh Trace' : '刷新轨迹'}
        </button>}
    </div>
    {phase === 'inactive' && !items.length && <p className="workflow-note">
      {en ? 'No displayable events were recorded for this step.' : '此步骤暂无可显示的执行记录。'}
    </p>}
    {items.length > 0 && <>
      <p className="workflow-note">
        {en ? `Newest first, up to ${traceLimit} events. Only execution metadata is shown.`
          : `按时间倒序显示，最多 ${traceLimit} 条。仅展示执行元数据。`}
      </p>
      <ol className="workflow-trace-list" tabIndex={0} aria-label={en ? 'Execution events, newest first' : '执行事件，最新在前'}>
        {items.map((item) => <li key={item.seq} className={`workflow-trace-item kind-${item.kind}`}>
          <div className="workflow-trace-meta">
            <span className="workflow-trace-badge">{eventLabels[item.kind][en ? 1 : 0]}</span>
            <span>#{item.seq}</span>
            {item.time !== undefined && <time dateTime={new Date(item.time).toISOString()}>{clock.format(item.time)}</time>}
            {item.engine && <code>{item.engine}</code>}
            {item.toolName && <strong>{item.toolName}</strong>}
            {!!item.turn && <span>{en ? `Round ${item.turn}` : `第 ${item.turn} 轮`}</span>}
            {item.durationMs !== undefined && <span>{item.durationMs.toLocaleString(locale)} ms</span>}
            {item.exitCode !== undefined && <span>{en ? 'Exit code' : '退出码'} {item.exitCode}</span>}
            {item.failed && <strong className="workflow-trace-failure">{en ? 'Failed' : '执行失败'}</strong>}
            {item.kind === 'usage_done' && <span>
              {en ? 'Input' : '输入'} {item.inputTokens ?? '—'} · {en ? 'Cached' : '缓存'} {item.cachedTokens ?? '—'}
              {' · '}{en ? 'Output' : '输出'} {item.outputTokens ?? '—'} tokens
            </span>}
          </div>
        </li>)}
      </ol>
    </>}
  </>
}

export function WorkflowExecutionTrace({ projectId, run, id }: {
  projectId: string
  run: WorkflowRun | null | undefined
  id: string
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const field = useId()
  const [taskId, setTaskId] = useState('')
  const { steps, current, selected } = traceSelection(run, taskId)
  return <section id={id} className="workflow-trace-drawer" aria-label={en ? 'Execution trace' : '执行轨迹'}>
    {steps.length > 0 && <div className="workflow-trace-toolbar">
      <label htmlFor={field}>{en ? 'Workflow step' : '工作流步骤'}</label>
      <select id={field} value={selected?.taskId ?? ''} onChange={(e) => setTaskId(e.currentTarget.value)}>
        <option value="">{en ? 'Follow current step' : '跟随当前步骤'}</option>
        {steps.map((step) => <option key={step.key} value={step.taskId}>
          {workflowStepTitle(locale, step.title)} · {workflowStepStatusLabel(locale, step.status)}
        </option>)}
      </select>
    </div>}
    {current ? <>
      <p className="workflow-note">
        {workflowStepTitle(locale, current.title)} · {workflowStepStatusLabel(locale, current.status)}
      </p>
      <TaskTrace key={current.taskId} projectId={projectId} taskId={current.taskId} pending={current.pending} />
    </> : <p className="workflow-note">
      {en ? 'Execution events appear when a step has a task.' : '步骤创建执行任务后，可在此查看轨迹。'}
    </p>}
  </section>
}
