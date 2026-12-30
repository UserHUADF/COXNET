import { useId, useRef, useState } from 'react'
import { useLocale, workflowStepTitle } from './i18n'
import { WorkflowRangeField } from './WorkflowPlanFields'
import { WorkflowSkipStep } from './WorkflowSkipStep'
import { WorkflowStageAcceptance } from './WorkflowStageAcceptance'
import { WorkflowTopicChoice } from './WorkflowTopicChoice'
import type { WorkflowRun } from './workflow'
import type { RunTarget, WorkflowCommand } from './workflowCommand'
import { canRunSteps, continuationRange, localEndpoint, workflowActions } from './workflowPlan'
import type { FileRecord } from './workspace'
import type { useWorkflowSession } from './useWorkflowSession'

export function WorkflowRunControls({ projectId, run, session, acceptanceDraft, cancelTarget,
  onCancelTarget, onSubmit, onWorkspaceFileSaved }: {
  projectId: string
  run: WorkflowRun
  session: ReturnType<typeof useWorkflowSession>
  acceptanceDraft?: { file: FileRecord; openId: number }
  cancelTarget: RunTarget | null
  onCancelTarget: (target: RunTarget | null) => void
  onSubmit: (command: WorkflowCommand) => void
  onWorkspaceFileSaved: (path: string) => void
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const id = useId()
  const cancelButton = useRef<HTMLButtonElement>(null)
  const [throughStep, setThroughStep] = useState(() => run.status === 'RANGE_COMPLETED' && session.snapshot
    ? localEndpoint(session.snapshot, continuationRange(run))?.key ?? '' : '')
  const { canContinue, canPause, canCancel, canSelectTopic } = workflowActions(run)
  if (!canCancel) return null
  const { blocked, pending, retry, acceptanceError, reload } = session
  const modelUnavailable = !session.snapshot?.modelConfigured
  const topicSelectionDisabled = blocked || (modelUnavailable && run.scope.endStep !== 'shortlist')
  const target = { runId: run.runId, expectedRevision: run.revision }
  const acceptStep = run.steps.find((step) => step.key === run.acceptStepKey)
  const skipStep = run.steps.find((step) => step.key === run.skipStepKey)
  const range = continuationRange(run, throughStep)
  const localEnd = run.status === 'RANGE_COMPLETED' && session.snapshot && localEndpoint(session.snapshot, range)
  const missingModel = !session.snapshot || !canRunSteps(session.snapshot, range.selected)
  const actionDisabled = blocked || missingModel || !range.valid
  const retryContinue = retry?.kind === 'continue' && (retry.input.throughStep ?? '') === range.throughStep
  const confirmId = `${id}-cancel-confirmation`

  return <div className="workflow-controls">
    {canSelectTopic && run.topicChoice && <WorkflowTopicChoice key={reload}
      choice={run.topicChoice} target={target} disabled={topicSelectionDisabled} pending={pending === 'select-topic'}
      retryNumber={retry?.kind === 'select-topic' ? retry.input.candidateNumber : undefined}
      onConfirm={(input) => onSubmit({ kind: 'select-topic', input })} />}
    {acceptStep && !session.recoverDraft && <WorkflowStageAcceptance key={JSON.stringify([acceptStep.key, acceptanceDraft?.openId])}
      reload={reload} onSaved={onWorkspaceFileSaved}
      draftTarget={session.draftTarget} setDraftTarget={session.setDraftTarget}
      projectId={projectId} target={{ ...target, stepKey: acceptStep.key }} stepTitle={acceptStep.title}
      disabled={blocked} pending={pending === 'accept'} preferredFile={acceptanceDraft?.file}
      retryVersionId={retry?.kind === 'accept' ? retry.input.sourceVersionId : undefined}
      submissionError={acceptanceError} onConfirm={(input) => onSubmit({ kind: 'accept', input })} />}
    {skipStep && <WorkflowSkipStep key={JSON.stringify([skipStep.key, reload])}
      target={{ ...target, stepKey: skipStep.key }} stepTitle={skipStep.title}
      disabled={blocked} pending={pending === 'skip'} retryReason={retry?.kind === 'skip' ? retry.input.reason : undefined}
      onConfirm={(input) => onSubmit({ kind: 'skip', input })} />}
    {run.status === 'RANGE_COMPLETED' && <WorkflowRangeField range={range} disabled={blocked} resuming onChange={setThroughStep} />}
    {localEnd && <button className="button outline" type="button" disabled={blocked} onClick={() => setThroughStep(localEnd.key)}>
      {en ? `Set local endpoint to “${workflowStepTitle(locale, localEnd.title)}”`
        : `改为仅运行至本机步骤「${localEnd.title}」`}
    </button>}
    {canPause && <p className="workflow-note" id={`${id}-pause-help`}>
      {en ? 'Pausing stops the current step. Resuming restarts that step.' : '暂停会停止当前步骤，继续时将重新执行该步骤。'}
    </p>}
    {modelUnavailable && ((canContinue && missingModel) || (canSelectTopic && run.scope.endStep !== 'shortlist')) && <p className="workflow-note">
      {acceptStep
        ? (en ? 'To continue offline, write or select a Markdown draft above and confirm it for this step. To generate text automatically, connect a model and refresh.'
          : '离线继续时，可在上方写入或选择 Markdown 稿件，核对后验收当前步骤。如需自动生成，请连接研究模型并刷新。')
        : (en ? 'The selected range requires a model. Connect one and refresh to continue.'
          : '当前范围包含模型步骤，请配置研究模型并刷新工作流状态，再继续本轮。')}
    </p>}
    {canContinue && !missingModel && range.selected.every((step) => step.requiresModel === false) && <p className="workflow-note">
      {en ? 'This range runs locally without a model call.' : '本次范围仅在本机执行，不调用模型。'}
    </p>}
    <div className="workflow-actions">
      {canContinue && <button className="button primary" type="button" disabled={actionDisabled && pending !== 'continue'}
        aria-disabled={pending === 'continue'} onClick={() => onSubmit({
          kind: 'continue', input: { ...target, throughStep: range.throughStep || undefined },
        })}>
        {pending === 'continue' ? (en ? 'Submitting…' : '正在提交…')
          : retryContinue ? (en ? 'Retry Continue' : '重试继续')
          : run.status === 'WAITING_CHECKPOINT' ? (en ? 'Confirm & Continue' : '确认并继续')
          : (en ? 'Continue Incomplete Steps' : '继续未完成的步骤')}
      </button>}
      {canPause && <button className="button outline" type="button" disabled={blocked && pending !== 'pause'}
        aria-disabled={pending === 'pause'} aria-describedby={`${id}-pause-help`}
        onClick={() => onSubmit({ kind: 'pause', input: target })}>
        {pending === 'pause' ? (en ? 'Pausing…' : '正在提交暂停…')
          : retry?.kind === 'pause' ? (en ? 'Retry Pause' : '重试暂停')
          : (en ? 'Pause Workflow' : '暂停工作流')}
      </button>}
      <button className="button outline" type="button" ref={cancelButton} disabled={blocked}
        aria-expanded={!!cancelTarget} aria-controls={cancelTarget ? confirmId : undefined}
        onClick={() => onCancelTarget(cancelTarget ? null : target)}>{en ? 'Cancel Run' : '取消本轮'}</button>
    </div>
    {cancelTarget && <div className="workflow-cancel-confirm" id={confirmId} role="group" aria-labelledby={`${confirmId}-help`}>
      <p className="workflow-note" id={`${confirmId}-help`}>
        {en ? 'This ends only the current run. Any running step will stop, and completed artifacts remain downloadable.'
          : '此操作只结束本轮。正在执行的步骤会停止，已完成的成果仍可下载。'}
      </p>
      <div className="workflow-actions">
        <button className="button outline workflow-cancel-action" type="button"
          disabled={blocked && pending !== 'cancel'} aria-disabled={pending === 'cancel'}
          onClick={() => onSubmit({ kind: 'cancel', input: cancelTarget })}>
          {pending === 'cancel' ? (en ? 'Cancelling…' : '正在提交取消…')
            : retry?.kind === 'cancel' ? (en ? 'Retry Cancel' : '重试取消本轮')
            : (en ? 'Confirm Cancel' : '确认取消本轮')}
        </button>
        <button className="button outline" type="button" disabled={pending !== null} onClick={() => {
          onCancelTarget(null)
          cancelButton.current?.focus()
        }}>{en ? 'Back' : '返回'}</button>
      </div>
    </div>}
  </div>
}
