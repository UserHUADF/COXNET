import { useEffect, useId, useRef, useState } from 'react'
import { t, useLocale, workflowRunStatusLabel, workflowStepMessage, workflowTitle } from './i18n'
import { useWorkflowSession } from './useWorkflowSession'
import { ManuscriptHandoff, WorkflowRunContext, WorkflowSteps } from './WorkflowArtifacts'
import { WorkflowExecutionConsole } from './WorkflowExecutionConsole'
import { WorkflowDraftEditor } from './WorkflowDraftEditor'
import { WorkflowProgress } from './WorkflowProgress'
import { WorkflowRunControls } from './WorkflowRunControls'
import { RunDetail, WorkflowRunHistory } from './WorkflowRunHistory'
import type { WorkflowRunLink } from './WorkflowRunHistory'
import { WorkflowSoftwareBundleDownload } from './WorkflowSoftwareBundleDownload'
import { WorkflowStartForm } from './WorkflowStartForm'
import { WorkflowSelectedTopic } from './WorkflowTopicChoice'
import { workflowArtifactPath } from './workflow'
import type { WorkflowRun } from './workflow'
import { isCurrentTarget } from './workflowCommand'
import type { RerunTarget, RunTarget, WorkflowCommand } from './workflowCommand'
import { canRunSteps, workflowActions, workflowProgress } from './workflowPlan'
import type { WorkflowTemplate } from './workflowPlan'
import type { BundleSelection } from './WorkspaceBundle'
import type { FileRecord } from './workspace'
import './workflow.css'

type PanelProps = {
  projectId: string
  templateId: WorkflowTemplate
  bundleSelection: BundleSelection
  onWorkspaceFileSaved: (path: string) => void
  refreshVersion?: number
  initialContestId?: string
  workflowRunLink?: WorkflowRunLink
  onDismissWorkflowRun?: () => void
  acceptanceDraft?: { file: FileRecord; openId: number }
  onClearAcceptanceDraft: (openId: number) => void
}

export function WorkflowPanel(props: PanelProps) {
  // Requests, confirmations and drafts belong to exactly one project/template.
  return <ProjectWorkflow key={JSON.stringify([props.projectId, props.templateId])} {...props} />
}

function ProjectWorkflow({ projectId, templateId, onWorkspaceFileSaved, refreshVersion = 0,
  initialContestId, workflowRunLink, onDismissWorkflowRun, acceptanceDraft, onClearAcceptanceDraft, bundleSelection }: PanelProps) {
  const locale = useLocale()
  const en = locale === 'en'
  const headingId = useId()
  const heading = useRef<HTMLHeadingElement>(null)
  const currentStep = useRef<HTMLLIElement>(null)
  const session = useWorkflowSession(projectId, refreshVersion)
  const { snapshot, blocked, readError, actionError, feedback, refresh, refreshing, retry, pending } = session
  const [rerunTarget, setRerunTarget] = useState<RerunTarget | null>(null)
  const [cancelTarget, setCancelTarget] = useState<RunTarget | null>(null)
  const run = snapshot?.run ?? null
  const progress = run && workflowProgress(run)
  const selectedRerun = isCurrentTarget(run, rerunTarget) ? rerunTarget : null
  const selectedCancel = isCurrentTarget(run, cancelTarget) ? cancelTarget : null
  const isNetwork = templateId === 'complex_network'
  const isReview = templateId === 'literature_review'
  const isPatent = templateId === 'patent_disclosure'
  const isSoftware = templateId === 'software_registration'
  const manuscript = run?.steps.find((step) => step.key === 'manuscript' && step.status === 'SUCCEEDED')
  const networkCheck = isNetwork && run?.steps.find((step) => step.key === 'check' && step.status === 'SUCCEEDED')
  const completedWithSkip = run?.status === 'COMPLETED' && !!progress?.skipped
  const showLinkedRunDetail = !!workflowRunLink && !(refreshing && !snapshot) && workflowRunLink.workflowRunId !== run?.runId
  const artifactProps = { projectId, bundleSelection, softwarePdfConfigured: snapshot?.softwarePdfConfigured,
    patentWordConfigured: snapshot?.patentWordConfigured }

  useEffect(() => {
    if (workflowRunLink && workflowRunLink.workflowRunId === run?.runId) heading.current?.focus()
  }, [workflowRunLink, run?.runId])

  async function submit(command: WorkflowCommand) {
    const control = document.activeElement
    const result = await session.submit(command)
    if (!result) return false
    setRerunTarget(null)
    setCancelTarget(null)
    if (result === 'applied' && command.kind === 'accept' && acceptanceDraft) {
      onClearAcceptanceDraft(acceptanceDraft.openId)
    }
    if (control instanceof HTMLButtonElement && document.activeElement === control) heading.current?.focus()
    return result === 'applied'
  }

  const renderRunSteps = (historicalRun: WorkflowRun) => <>
    <WorkflowSelectedTopic choice={historicalRun.topicChoice} />
    <WorkflowRunContext run={historicalRun} />
    <WorkflowSteps {...artifactProps} run={historicalRun} />
    <WorkflowSoftwareBundleDownload projectId={projectId} run={historicalRun} />
  </>

  return (
    <section className="workflow-panel" id="project-workflow" aria-labelledby={headingId}
      data-workflow-run-id={run?.runId}>
      <div className="workflow-heading">
        <h4 id={headingId} ref={heading} tabIndex={-1}>{workflowTitle(locale, templateId)}</h4>
        <div className="workflow-actions">
          <p className="workflow-run-status" role="status" data-status={run?.status}>
            {completedWithSkip ? t(locale, 'panel.workflow.completed')
              : run ? workflowRunStatusLabel(locale, run.status)
              : snapshot && t(locale, 'panel.workflow.notStarted')}
          </p>
          <button className="button outline workflow-refresh" type="button" disabled={refreshing || pending !== null} onClick={refresh}>
            {refreshing ? (en ? 'Refreshing…' : '正在刷新…') : (en ? 'Refresh Workflow' : '刷新工作流状态')}
          </button>
        </div>
      </div>
      {showLinkedRunDetail && <div className="workflow-run-detail" data-workflow-run-id={workflowRunLink.workflowRunId}>
        <RunDetail key={workflowRunLink.workflowRunId} projectId={projectId} runId={workflowRunLink.workflowRunId}
          workflowRunLink={workflowRunLink} onClose={onDismissWorkflowRun} renderSteps={renderRunSteps} />
      </div>}
      {refreshing && !snapshot && (
        <div className="loading-state" role="status">
          <p>{en ? 'Loading workflow…' : '正在读取工作流…'}</p>
          <div className="loading-lines" aria-hidden="true"><span /><span /></div>
        </div>
      )}
      {readError && <p className="form-error" role="alert">{workflowStepMessage(locale, readError)}</p>}
      {feedback && <p className="workflow-note" role="status">{feedback}</p>}
      {run && progress && <WorkflowProgress run={run} progress={progress} onLocate={() => currentStep.current?.focus()} />}
      <WorkflowExecutionConsole projectId={projectId} run={run} />
      {session.recoverDraft && (snapshot || readError) && <section className="workflow-acceptance">
        <WorkflowDraftEditor projectId={projectId} target={session.recoverDraft}
          draftTarget={session.recoverDraft} setDraftTarget={session.setDraftTarget}
          pending={pending !== null} onSaved={onWorkspaceFileSaved} />
      </section>}
      {acceptanceDraft && !run?.acceptStepKey && <p className="workflow-note" role="status">
        {refreshing
          ? (en ? 'Checking steps eligible for acceptance…' : '正在核对可验收的步骤…')
          : (en
              ? <>No step is currently awaiting acceptance. Selected manuscript: <bdi>{acceptanceDraft.file.path}</bdi>.</>
              : <>当前没有可验收的步骤。已选稿件为 <bdi>{acceptanceDraft.file.path}</bdi>。</>)}
      </p>}
      {run && progress && <WorkflowRunControls key={JSON.stringify([run.runId, run.revision])}
        projectId={projectId} run={run} session={session} acceptanceDraft={acceptanceDraft}
        onWorkspaceFileSaved={onWorkspaceFileSaved}
        cancelTarget={selectedCancel} onCancelTarget={(target) => {
          setRerunTarget(null)
          setCancelTarget(target)
        }} onSubmit={(command) => void submit(command)} />}
      {actionError && !workflowActions(run).canStart && <p className="form-error" role="alert">
        {workflowStepMessage(locale, actionError)}
      </p>}
      {isReview && run?.sourceCount !== undefined && <p className="workflow-note">
        {en
          ? `Frozen ${run.sourceCount} verified source(s) for this run (limit: ${run.targetPaperCount}).`
          : `本轮已固定 ${run.sourceCount} 条来源，纳入上限为 ${run.targetPaperCount} 条。`}
      </p>}
      {run?.language && <p className="workflow-note">
        {en
          ? `Writing in ${run.language === 'zh' ? 'Chinese' : 'English'} with ${run.sourceCount ?? 0} verified source(s) included.`
          : `本轮使用${run.language === 'zh' ? '中文' : '英文'}写作，纳入 ${run.sourceCount ?? 0} 条已核验来源。`}
      </p>}
      {run && <WorkflowRunContext run={run} />}
      {isSoftware && snapshot?.softwarePdfConfigured === false && <p className="workflow-note">
        {en
          ? <>PDF export requires a font. Set <code>RESEARCH_PDF_FONT</code> on the server to an embeddable TrueType font file, then restart and refresh.</>
          : <>PDF 导出需要字体。请在服务端设置 <code>RESEARCH_PDF_FONT</code> 指向可嵌入的 TrueType 字体文件，重启服务后刷新页面。</>}
      </p>}
      {isPatent && snapshot?.patentWordConfigured === false && <p className="workflow-note">
        {en
          ? <>To download Word documents with figures, configure <code>RESEARCH_WORD_PYTHON</code> and <code>RESEARCH_PDF_FONT</code> on the server with Pillow installed, then restart and refresh.</>
          : <>要下载带附图的 Word，请在服务端设置 <code>RESEARCH_WORD_PYTHON</code> 和 <code>RESEARCH_PDF_FONT</code>，并在该 Python 环境中安装附图导出所需的可选依赖 Pillow。配置后请重启服务并刷新页面。</>}
      </p>}
      {run?.workflowKey === 'proposal-v2' && <p className="workflow-note">
        {en ? 'Sections are saved individually. This run can resume from any incomplete section.' : '正文各节分别保存。本轮可从未完成的一节继续。'}
      </p>}
      {run && <WorkflowSteps {...artifactProps} run={run} currentKey={progress?.current?.key} currentRef={currentStep}
        rerun={{
          selected: selectedRerun?.stepKey,
          disabled: blocked,
          canRun: (step) => !!snapshot && canRunSteps(snapshot, [step]),
          pending: pending === 'rerun',
          retry: retry?.kind === 'rerun' && retry.input.stepKey === selectedRerun?.stepKey,
          onSelect: (target) => {
            setCancelTarget(null)
            setRerunTarget(target)
          },
          onConfirm: () => {
            if (selectedRerun) void submit({ kind: 'rerun', input: selectedRerun })
          },
          onCancel: () => setRerunTarget(null),
        }} />}
      {run && <WorkflowSoftwareBundleDownload projectId={projectId} run={run} />}
      <WorkflowSelectedTopic choice={run?.topicChoice} />
      {run && networkCheck && networkCheck.artifactId && <p className="workflow-note">
        <a className="workflow-download" href={workflowArtifactPath(projectId, run.runId, networkCheck.key, networkCheck.artifactId)}
          download>{en ? 'Download the delivery report' : '下载交付核对报告'}</a>
        {en ? ' · Check unresolved claims, references and results before submission.' : ' · 投稿前请核对待补证据、引用和实验结果。'}
      </p>}
      {run && manuscript?.artifactId && <ManuscriptHandoff key={manuscript.artifactId}
        projectId={projectId} runId={run.runId} artifactId={manuscript.artifactId} onSaved={onWorkspaceFileSaved} />}
      {isNetwork && manuscript?.artifactId && <p className="workflow-note">{en
        ? 'Once saved, open the manuscript in Manuscripts for multi-round review, Word export or LaTeX typesetting.'
        : '保存后，在「稿件与排版」打开论文，可发起多轮审稿、导出 Word 或使用 LaTeX 排版。'}</p>}
      {snapshot && <WorkflowStartForm projectId={projectId} templateId={templateId} snapshot={snapshot}
        initialContestId={initialContestId} onWorkspaceFileSaved={onWorkspaceFileSaved} blocked={blocked}
        pending={pending === 'start'} retry={retry?.kind === 'start'} onRevise={session.reviseStart} onRefresh={refresh}
        onStart={(input) => submit({ kind: 'start', input })} />}
      {actionError && workflowActions(run).canStart && <p className="form-error" role="alert">
        {workflowStepMessage(locale, actionError)}
      </p>}
      <WorkflowRunHistory projectId={projectId} currentRunId={run?.runId} renderSteps={renderRunSteps} />
    </section>
  )
}
