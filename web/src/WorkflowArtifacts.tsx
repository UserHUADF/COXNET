import { useEffect, useId, useRef, useState } from 'react'
import type { Ref } from 'react'
import { useLocale, workflowStepMessage, workflowStepStatusLabel, workflowStepTitle } from './i18n'
import { errorMessage } from './projects'
import { WorkflowArtifactHistory } from './WorkflowArtifactHistory'
import { WorkflowCourseSummary } from './WorkflowCourseOptions'
import { NetworkResults } from './WorkflowNetworkOptions'
import { WorkflowPatentFigureLinks } from './WorkflowPatentFigureLinks'
import { WorkflowPatentSummary } from './WorkflowPatentOptions'
import { WorkflowProposalSummary } from './WorkflowProposalOptions'
import { WorkflowSoftwareSummary } from './WorkflowSoftwareOptions'
import { WorkflowSoftwarePdfDownload } from './WorkflowSoftwarePdfDownload'
import { isSoftwarePdfStep, saveManuscript, workflowArtifactPath } from './workflow'
import type { WorkflowRun } from './workflow'
import type { RerunTarget } from './workflowCommand'
import { WorkspaceArtifactBundleAdd } from './WorkspaceBundle'
import type { BundleSelection } from './WorkspaceBundle'

export function WorkflowRunContext({ run }: { run: WorkflowRun }) {
  const locale = useLocale()
  const en = locale === 'en'
  if (run.status === 'IMPORTED') {
    const network = run.workflowKey === 'complex-network-v1'
    const hasResults = network && run.steps.some((step) => step.networkResults)
    return <p className="workflow-note">
      {en ? 'Imported runs are read-only. Start a new run to recompute.' : '导入的运行记录为只读历史。需要重新计算时，请开始新一轮。'}
      {network && (hasResults
        ? (en ? ' Download the figures and data from the baseline step or its artifact history.'
          : '在网络鲁棒性基线步骤或成果历史中可下载图表和数据。')
        : (en ? ' Older archives may contain only reports. Check artifact history for any accompanying figures.'
          : '旧版归档可能仅含报告，可在成果历史中核对是否有附带图表。'))}
    </p>
  }
  const options = run.networkOptions
  const skippedTitles = run.skippedSteps?.map((key) => {
    const step = run.steps.find((item) => item.key === key)
    return step ? workflowStepTitle(locale, step.title) : key
  })
  const skippedList = skippedTitles?.length
    ? (en ? ` · Skipped at start: ${skippedTitles.join(', ')}` : ` · 启动时跳过步骤：${skippedTitles.join('、')}`)
    : ''
  const customOrderList = run.stepOrder?.length
    ? (en
        ? ` · Custom step order: ${run.steps.map((s) => workflowStepTitle(locale, s.title)).join(' → ')}`
        : ` · 自定义步骤顺序：${run.steps.map((s) => s.title).join(' → ')}`)
    : ''
  return <>
    <WorkflowProposalSummary run={run} />
    <WorkflowCourseSummary run={run} />
    <WorkflowSoftwareSummary run={run} />
    <WorkflowPatentSummary run={run} />
    {run.projectTitle && <p className="workflow-note">{en ? 'Research title' : '本轮研究题目'} <bdi>{run.projectTitle}</bdi></p>}
    {run.workflowKey === 'complex-network-v1' && <p className="workflow-note">
      {run.networkVersionId ? <>
        {en ? 'Edge list' : '本轮边表'} <bdi>{run.networkPath}</bdi> · {en ? 'Version' : '版本'} <bdi>{run.networkVersionId}</bdi> · {
          run.networkDirected ? (en ? 'Directed' : '有向') : (en ? 'Undirected' : '无向')}
        {run.networkSHA256 && <> · SHA-256 <code title={run.networkSHA256}>{run.networkSHA256.slice(0, 12)}</code></>}
        {!!options?.weightColumn && <> · {en ? 'Weight column' : '权重列号'} {options.weightColumn}</>}
        {!!options?.timeColumn && <> · {en ? 'Time column' : '时间列号'} {options.timeColumn}
          {en ? ` (${options.timeBins || 6} bins)` : `（${options.timeBins || 6} 个时间窗）`}</>}
        {!!options?.edgeBudget && <> · {en ? 'Edge removal budget' : '删边预算'} {options.edgeBudget}</>}
      </> : (en
        ? 'No edge list was selected. Missing data stays marked TODO. Start a new run to link an edge list.'
        : '本轮未绑定边表，缺失数据保留待补标记。需要补充或更换边表时，请开始新一轮。')}
    </p>}
    {run.contest && <p className="workflow-note">
      {en ? 'Contest spec' : '竞赛规格'} <bdi>{run.contest.name}</bdi>
      {en
        ? ` (${run.contest.language === 'en' ? 'English' : 'Chinese'} · Rules verified ${run.contest.verifiedAt})`
        : `（${run.contest.language === 'en' ? '英文' : '中文'} · 规则校验 ${run.contest.verifiedAt}）`}
    </p>}
    {(run.model || run.reasoningEffort) && <p className="workflow-note">
      {run.model && <>{en ? 'Model' : '本轮模型'} <bdi>{run.model}</bdi> · </>}
      {en ? 'Reasoning' : '推理档'} <bdi>{run.reasoningEffort || (en ? 'Default' : '默认')}</bdi>
    </p>}
    {(run.maxStepRetries !== undefined || skippedList || customOrderList) && <p className="workflow-note">
      {run.maxStepRetries !== undefined && (en ? <>Max step retries: {run.maxStepRetries}</> : <>单步重试上限 {run.maxStepRetries} 次</>)}
      {skippedList}
      {customOrderList}
    </p>}
    {run.evidenceTasks && run.evidenceTasks.length > 0 && <p className="workflow-note">
      {en
        ? `Linked ${run.evidenceTasks.length} paired compute receipt(s) (${run.evidenceTasks.map((item) => item.inputPath).join(', ')})`
        : `本轮已衔接配对计算回执 ${run.evidenceTasks.length} 份（${run.evidenceTasks.map((item) => item.inputPath).join('、')}）`}
    </p>}
  </>
}

export function WorkflowSteps({ projectId, currentKey, currentRef, run, rerun, softwarePdfConfigured, patentWordConfigured, bundleSelection }: {
  projectId: string
  currentKey?: string
  currentRef?: Ref<HTMLLIElement>
  run: WorkflowRun
  bundleSelection: BundleSelection
  softwarePdfConfigured?: boolean
  patentWordConfigured?: boolean
  rerun?: {
    selected?: string
    disabled: boolean
    canRun: (step: WorkflowRun['steps'][number]) => boolean
    pending: boolean
    retry: boolean
    onSelect: (target: RerunTarget) => void
    onConfirm: () => void
    onCancel: () => void
  }
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const confirmationId = useId()
  const selectedButton = useRef<HTMLButtonElement>(null)
  const softwarePdfEnabled = softwarePdfConfigured === true
    && (run.workflowKey === 'software-registration-v1' || run.workflowKey === 'software-registration-v2')
  return (
    <ol className="workflow-steps" aria-label={en ? 'Workflow steps' : '工作流步骤'}>
      {run.steps.map((step) => {
        const displayTitle = workflowStepTitle(locale, step.title)
        const selected = rerun?.selected === step.key
        const eligible = !!rerun && step.rerunnable === true
        const skipped = step.status === 'SKIPPED'
        const runLabel = skipped ? (en ? 'Run Step' : '运行此步骤') : (en ? 'Rerun Step' : '重跑此步骤')
        const currentRun = !!rerun && run.status !== 'IMPORTED'
        const canDownload = step.status === 'SUCCEEDED' && (currentRun || !!step.artifactId)
        const downloadLabel = currentRun
          ? (en ? 'Download Current Artifact' : '下载当前成果')
          : (en ? 'Download Run Artifact' : '下载该轮成果')
        const hasHistory = (step.artifactCount ?? 0) > 0 || step.status === 'SUCCEEDED' || step.status === 'STALE'
        const pdfStep = softwarePdfEnabled && isSoftwarePdfStep(step.key) ? step.key : undefined
        const patentFigures = run.workflowKey === 'patent-disclosure-v2' && step.key === 'figures'
        const networkArtifact = run.workflowKey === 'complex-network-v1' && step.key === 'baseline'
          && canDownload && step.artifactId && step.networkResults === true
          ? workflowArtifactPath(projectId, run.runId, step.key, step.artifactId) : undefined
        return <li key={step.key} data-workflow-step-key={step.key}
          ref={currentKey === step.key ? currentRef : undefined}
          tabIndex={currentKey === step.key ? -1 : undefined}
          aria-current={currentKey === step.key ? 'step' : undefined}>
          <div className="workflow-step-heading">
            <strong dir="auto">{displayTitle}</strong>
            <span className="workflow-step-status" data-status={step.status}>{workflowStepStatusLabel(locale, step.status)}</span>
          </div>
          {(step.model || step.reasoningEffort) && <p className="workflow-note">
            {step.model && <>{en ? 'Step model' : '步骤模型'} <bdi>{step.model}</bdi> · </>}
            {en ? 'Reasoning' : '推理档'} <bdi>{step.reasoningEffort || (en ? 'Default' : '默认')}</bdi>
          </p>}
          {step.message && <p className="workflow-note workflow-step-message" dir="auto">{workflowStepMessage(locale, step.message)}</p>}
          {step.source && <p className="workflow-note">
            {en ? 'Workspace source' : '工作区来源'} <bdi>{step.source.path}</bdi> · {en ? 'Version' : '版本'} <bdi>{step.source.versionId}</bdi>
          </p>}
          {(canDownload || eligible) && <div className="workflow-actions">
            {canDownload && <a className="workflow-download"
              href={workflowArtifactPath(projectId, run.runId, step.key, step.artifactId)}
              aria-label={en ? `${downloadLabel}: ${displayTitle}` : `${downloadLabel}：${displayTitle}`} download>{downloadLabel}</a>}
            {canDownload && <WorkspaceArtifactBundleAdd artifactId={step.artifactId} name={step.artifactName}
              size={step.artifactSize} selection={bundleSelection} />}
            {canDownload && pdfStep && step.artifactId && (
              <WorkflowSoftwarePdfDownload projectId={projectId} runId={run.runId} stepKey={pdfStep}
                stepTitle={displayTitle} artifactId={step.artifactId} />
            )}
            {canDownload && patentFigures && step.artifactId && (
              <WorkflowPatentFigureLinks projectId={projectId} runId={run.runId} artifactId={step.artifactId}
                wordEnabled={patentWordConfigured === true} />
            )}
            {rerun && eligible && <button className="button outline" type="button" disabled={rerun.disabled || !rerun.canRun(step)}
              aria-label={en ? `${runLabel}: ${displayTitle}` : `${runLabel}：${displayTitle}`} aria-expanded={selected}
              aria-controls={selected ? confirmationId : undefined} onClick={(event) => {
                if (selected) rerun.onCancel()
                else {
                  selectedButton.current = event.currentTarget
                  rerun.onSelect({ runId: run.runId, expectedRevision: run.revision, stepKey: step.key })
                }
              }}>{runLabel}</button>}
          </div>}
          {networkArtifact && <NetworkResults key={networkArtifact}
            svg={`${networkArtifact}/network.svg`} csv={`${networkArtifact}/network.csv`} />}
          {rerun && selected && <div className="workflow-rerun-confirm" id={confirmationId} role="group" aria-labelledby={`${confirmationId}-help`}>
            <p className="workflow-note" id={`${confirmationId}-help`}>
              {skipped
                ? (en ? `Run "${displayTitle}" only.` : `仅运行「${displayTitle}」。`)
                : (en
                    ? `Rerun "${displayTitle}" only. Previous artifacts remain downloadable from history, and downstream outputs will be marked for recomputation.`
                    : `仅重跑「${displayTitle}」。旧成果仍可从历史下载，后续已生成的成果会标为待重算。`)}
            </p>
            <div className="workflow-actions">
              <button className="button primary" type="button" disabled={!eligible || !rerun.canRun(step) || (rerun.disabled && !rerun.pending)}
                aria-disabled={rerun.pending} onClick={rerun.onConfirm}>
                {rerun.pending
                  ? (en ? 'Submitting…' : '正在提交…')
                  : en
                    ? `${rerun.retry ? 'Retry ' : 'Confirm '}${skipped ? 'Run' : 'Rerun'}`
                    : `${rerun.retry ? '重试' : '确认'}${skipped ? '运行' : '重跑'}`}
              </button>
              <button className="button outline" type="button" disabled={rerun.pending} onClick={() => {
                rerun.onCancel()
                selectedButton.current?.focus()
              }}>{en ? 'Cancel' : '取消'}</button>
            </div>
          </div>}
          {hasHistory && <WorkflowArtifactHistory projectId={projectId} runId={run.runId} stepKey={step.key}
            stepTitle={step.title} artifactId={step.artifactId} count={step.artifactCount}
            softwarePdfEnabled={pdfStep !== undefined} patentFigures={patentFigures}
            patentWordConfigured={patentWordConfigured} bundleSelection={bundleSelection} />}
        </li>
      })}
    </ol>
  )
}

export function ManuscriptHandoff({ projectId, runId, artifactId, onSaved }: {
  projectId: string
  runId: string
  artifactId: string
  onSaved: (path: string) => void
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const active = useRef<AbortController | null>(null)
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => () => active.current?.abort(), [])

  async function save() {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setSaving(true)
    setError('')
    try {
      const file = await saveManuscript(projectId, runId, AbortSignal.any([controller.signal, AbortSignal.timeout(10_000)]), artifactId)
      if (controller.signal.aborted) return
      onSaved(file.path)
      setSaved(true)
    } catch (cause) {
      if (!controller.signal.aborted) setError(errorMessage(cause))
    } finally {
      active.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  return <div className="workflow-actions">
    {saved ? <a className="workflow-download" href="#project-workspace">{en ? 'Go to Text Workspace' : '前往文本工作区'}</a> :
      <button className="button outline" type="button" disabled={saving} onClick={() => void save()}>
        {saving ? (en ? 'Saving manuscript…' : '正在保存稿件…') : (en ? 'Save Manuscript to Workspace' : '保存稿件到工作区')}
      </button>}
    {error && <p className="form-error" role="alert">{workflowStepMessage(locale, error)}</p>}
  </div>
}
