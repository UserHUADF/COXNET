import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { useLocale } from './i18n'
import { errorMessage, ProjectApiError } from './projects'
import {
  acceptWorkflow, cancelWorkflow, continueWorkflow, getWorkflow, isWorkflowActive, pauseWorkflow,
  rerunWorkflow, selectWorkflowTopic, skipWorkflow, startWorkflow,
} from './workflow'
import type { WorkflowRun, WorkflowSnapshot } from './workflow'
import {
  currentAttempt, isCurrentTarget, isDefiniteRejection, latestRun, prepareAttempt,
} from './workflowCommand'
import type { WorkflowAttempt, WorkflowCommand } from './workflowCommand'
import { allowsWorkflowCommand, workflowActions } from './workflowPlan'
import { draftMatches, projectDraft } from './workflowDraft'
import type { AcceptanceTarget } from './WorkflowStageAcceptance'

const workflowErrorsEn: Record<string, string> = {
  WORKFLOW_RETRY_BUDGET_EXCEEDED: 'This step reached its retry limit. Skip it if optional, or cancel the run before starting a new one.',
  WORKFLOW_DEPENDENCY_REQUIRED: 'Complete or update the preceding steps first.',
  WORKFLOW_HISTORICAL_ORDER: 'This older step order cannot continue. Keep the existing outputs and start a new run in the current order.',
  REQUEST_ID_CONFLICT: 'This request ID was already used for a different action.',
  MODEL_RUN_BUDGET_EXCEEDED: 'Increase the model run limit in Project Settings before continuing.',
  MODEL_UNAVAILABLE: 'Connect a model and refresh the workflow.',
  WORKFLOW_MODEL_UNAVAILABLE: 'The selected model is unavailable. Refresh the workflow and check the model settings.',
  SOURCE_REQUIRED: 'Verify and save a source in the project library first.',
  INVALID_STEP_ORDER: 'Check the step order and its prerequisites.',
}

function requestSignal(controller: AbortController) {
  return AbortSignal.any([controller.signal, AbortSignal.timeout(10_000)])
}

function dispatchWorkflow(projectId: string, attempt: WorkflowAttempt, signal: AbortSignal) {
  const { requestId, kind, input } = attempt
  switch (kind) {
    case 'start': return startWorkflow(projectId, { ...input, requestId }, signal)
    case 'continue': return continueWorkflow(projectId, { ...input, requestId }, signal)
    case 'pause': return pauseWorkflow(projectId, { ...input, requestId }, signal)
    case 'cancel': return cancelWorkflow(projectId, { ...input, requestId }, signal)
    case 'rerun': return rerunWorkflow(projectId, { ...input, requestId }, signal)
    case 'accept': return acceptWorkflow(projectId, { ...input, requestId }, signal)
    case 'skip': return skipWorkflow(projectId, { ...input, requestId }, signal)
    case 'select-topic': return selectWorkflowTopic(projectId, { ...input, requestId }, signal)
  }
}

function useWorkflowSnapshot(projectId: string, refreshVersion: number) {
  const [snapshot, setSnapshot] = useState<WorkflowSnapshot | null>(null)
  const [refreshing, setRefreshing] = useState(true)
  const [reload, setReload] = useState(0)
  const [readError, setReadError] = useState('')
  const currentRun = useEffectEvent(() => snapshot?.run ?? null)
  const reading = useRef<AbortController | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    reading.current = controller
    let timer: number | undefined
    let active = isWorkflowActive(currentRun())
    let failures = 0
    let inFlight = false

    async function read() {
      if (controller.signal.aborted || inFlight) return
      inFlight = true
      window.clearTimeout(timer)
      try {
        const next = await getWorkflow(projectId, requestSignal(controller))
        if (controller.signal.aborted) return
        active = isWorkflowActive(latestRun(currentRun(), next.run))
        setSnapshot((current) => ({ ...next, run: latestRun(current?.run, next.run) }))
        setReadError('')
        failures = 0
      } catch (error) {
        if (controller.signal.aborted) return
        failures++
        if (error instanceof ProjectApiError && isDefiniteRejection(error.status)) active = false
        setReadError(errorMessage(error))
      } finally {
        inFlight = false
        if (!controller.signal.aborted) {
          setRefreshing(false)
          // Keep polling a running job across transient network failures, without
          // hammering an offline server. Reconnecting triggers an immediate read.
          if (active) timer = window.setTimeout(read, 1_000 * 2 ** Math.min(failures, 4))
        }
      }
    }

    setRefreshing(true)
    void read()
    window.addEventListener('online', read)
    return () => {
      window.removeEventListener('online', read)
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [projectId, reload, refreshVersion])

  function refresh() {
    reading.current?.abort()
    setRefreshing(true)
    setReload((value) => value + 1)
  }

  function applyResponse(previous: WorkflowRun | null, updated: WorkflowRun) {
    setSnapshot((current) => {
      // Another client may have started a run while the command was in flight.
      if (!current || (current.run?.runId !== previous?.runId && current.run?.runId !== updated.runId)) return current
      return { ...current, run: latestRun(current.run, updated) }
    })
    refresh()
  }

  function markModelUnavailable() {
    setSnapshot((current) => current && { ...current, modelConfigured: false })
  }

  return { snapshot, refreshing, reload, readError, refresh, applyResponse, markModelUnavailable }
}

export function useWorkflowSession(projectId: string, refreshVersion: number) {
  const en = useLocale() === 'en'
  const { snapshot, applyResponse, markModelUnavailable, refresh, refreshing, reload, readError } =
    useWorkflowSnapshot(projectId, refreshVersion)
  const submission = useRef<AbortController | null>(null)
  const [actionError, setActionError] = useState('')
  const [acceptError, setAcceptError] = useState<AcceptanceTarget & { message: string }>()
  const [feedback, setFeedback] = useState('')
  const [previous, setPrevious] = useState<WorkflowAttempt | null>(null)
  const [pending, setPending] = useState<WorkflowCommand['kind'] | null>(null)
  const [draftTarget, setDraftTarget] = useState(() => projectDraft(projectId)?.target)
  const run = snapshot?.run ?? null
  const retry = currentAttempt(previous, run)
  const busy = refreshing || readError !== '' || pending !== null
  const blocked = busy || !!draftTarget
  const recoverDraft = draftTarget && (!workflowActions(run).canCancel
    || !draftMatches(draftTarget, run?.runId, run?.acceptStepKey)
    || !run?.steps.some((step) => step.key === draftTarget.stepKey)) ? draftTarget : undefined

  useEffect(() => () => submission.current?.abort(), [projectId])

  async function submit(command: WorkflowCommand) {
    if (submission.current || blocked || projectDraft(projectId) || !snapshot || !allowsWorkflowCommand(snapshot, command)) return
    const controller = new AbortController()
    submission.current = controller
    setPending(command.kind)
    setActionError('')
    setAcceptError(undefined)
    setFeedback('')
    let attempt: WorkflowAttempt | null = null
    try {
      attempt = prepareAttempt(command, run, retry)
      const updated = await dispatchWorkflow(projectId, attempt, requestSignal(controller))
      if (controller.signal.aborted) return
      setPrevious(null)
      if (attempt.kind === 'accept') setFeedback(en
        ? 'Accepted the selected manuscript as the step artifact.' : '已将所选稿件验收为步骤成果。')
      if (attempt.kind === 'skip') setFeedback(en ? 'Step skipped.' : '已跳过该步骤。')
      if (attempt.kind === 'select-topic') setFeedback(en ? 'Topic confirmed.' : '选题已确认。')
      applyResponse(run, updated)
      return 'applied' as const
    } catch (error) {
      if (controller.signal.aborted) return
      const code = error instanceof ProjectApiError ? error.code : undefined
      if (code === 'REVISION_CONFLICT' || code === 'WORKFLOW_STATE_CONFLICT') {
        setPrevious(null)
        setFeedback(en ? 'Workflow state changed. Review the latest progress.' : '工作流状态已更新，请查看最新进度。')
        refresh()
        return 'conflict' as const
      }
      const budgetExceeded = code === 'MODEL_RUN_BUDGET_EXCEEDED'
      const message = (en && code && workflowErrorsEn[code]) || (budgetExceeded
        ? '项目模型运行次数已达技术上限，请在「项目设置」调高上限后继续。' : errorMessage(error))
      if (attempt?.kind === 'accept') setAcceptError({ ...attempt.input, message })
      else setActionError(message)
      if (code === 'MODEL_UNAVAILABLE') markModelUnavailable()
      if (code === 'WORKFLOW_MODEL_UNAVAILABLE') refresh()
      // A timeout, an unreadable response or a 5xx may follow a committed transaction.
      const rejected = code === 'MODEL_UNAVAILABLE' || budgetExceeded
        || (error instanceof ProjectApiError && isDefiniteRejection(error.status))
      setPrevious(rejected ? null : attempt)
      if (!rejected && attempt) refresh()
    } finally {
      submission.current = null
      if (!controller.signal.aborted) setPending(null)
    }
  }

  function reviseStart() {
    if (blocked || submission.current || retry?.kind !== 'start') return
    setPrevious(null)
    setActionError('')
    refresh()
  }

  return {
    snapshot, refreshing, reload, readError, refresh, feedback, retry, pending, blocked, submit, reviseStart,
    draftTarget, setDraftTarget, recoverDraft,
    actionError: previous && !retry ? '' : actionError,
    acceptanceError: acceptError && isCurrentTarget(run, acceptError) && run?.acceptStepKey === acceptError.stepKey
      ? acceptError : undefined,
  }
}
