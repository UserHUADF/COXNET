import { useLocale, workflowStepTitle } from './i18n'
import type { WorkflowRun } from './workflow'
import type { workflowProgress } from './workflowPlan'

type Progress = ReturnType<typeof workflowProgress>

function nextAction(run: WorkflowRun, current: Progress['current'], en: boolean) {
  switch (run.status) {
    case 'WAITING_TOPIC_CHOICE':
      return en ? 'Select a shortlisted topic before continuing.' : '请核对入围题目，确认后再推进本轮。'
    case 'WAITING_CHECKPOINT':
      if (run.workflowKey === 'complex-network-v1') {
        if (current?.key === 'baseline') return en
          ? 'Check network construction, controls and validation criteria before running the baseline.'
          : '核对构网口径、零模型和验证标准，确认后进入基线分析。'
        if (current?.key === 'introduction') return en
          ? 'Check the outline and supporting evidence for each figure before drafting.'
          : '核对论文大纲、图表与各项主张的证据，确认后开始分节写作。'
      }
      if (run.workflowKey === 'software-registration-v2' && current?.key === 'program') {
        if (current.requiresModel === false) return en
          ? 'Check the manual. The next step assembles the pinned source code locally.'
          : '请先核对操作手册草稿。下一步将在本机整理已固定的源码。'
        return en
          ? 'Check the manual. Without source code, the next step generates a Python sample for review.'
          : '请先核对操作手册草稿。若无可用源码，下一步会生成待核对的 Python 示例。'
      }
      return en ? 'Review the completed work, then confirm to continue.' : '请核对已完成的成果，再确认运行下一步。'
    case 'PAUSING':
      return en ? 'You can resume once the current step stops.' : '当前步骤停止后即可继续运行。'
    case 'PAUSED':
      return en ? 'Resume from the unfinished step. Completed artifacts remain available.'
        : '继续时从未完成的步骤开始，已完成的成果仍可下载。'
    case 'INTERRUPTED':
      return en ? 'The run was interrupted. Continue to retry the unfinished step with the saved inputs.'
        : '运行已中断。继续后会沿用本轮保存的输入，重新执行未完成的步骤。'
    case 'FAILED':
      return en ? 'Check the failed step below before retrying. Completed artifacts remain available.'
        : '请先查看失败步骤的提示，再重试该步骤。已完成的成果仍可下载。'
    case 'CANCELLED':
      return en ? 'Completed artifacts remain available. Start a new run to change inputs.'
        : '已完成的成果仍可下载。需要更新输入时，可开始新一轮。'
  }
}

export function WorkflowProgress({ run, progress, onLocate }: {
  run: WorkflowRun
  progress: Progress
  onLocate: () => void
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const { total, completed, skipped, stale, current } = progress
  if (!total || run.status === 'IMPORTED') return null
  const addressed = completed + skipped
  const ordinal = current ? run.steps.indexOf(current) + 1 : 0
  const start = run.steps.find((step) => step.key === run.scope.startStep)
  const end = run.steps.find((step) => step.key === run.scope.endStep)
  const hint = nextAction(run, current, en)
  const active = current && ['RUNNING', 'QUEUED', 'CANCELLING'].includes(current.status)
  return <div className="workflow-progress">
    <div className="workflow-progress-summary" role="status" aria-atomic="true">
      <strong>{en ? `${completed} of ${total} completed` : `已完成 ${completed} / ${total} 步`}</strong>
      {!!skipped && <span>{en ? `${skipped} skipped` : `跳过 ${skipped} 步`}</span>}
      {!!stale && <span className="workflow-stale">{en ? `${stale} to recompute` : `待重算 ${stale} 步`}</span>}
      {current && <span className="workflow-current-title">
        {active ? (en ? 'Current' : '当前') : (en ? 'Next' : '下一步')} · {ordinal}. {workflowStepTitle(locale, current.title)}
      </span>}
    </div>
    <progress max={total} value={addressed} aria-label={en ? 'Run progress' : '本轮进度'}
      aria-valuetext={en ? `${completed} completed, ${skipped} skipped, ${total} total`
        : `已完成 ${completed} 步，跳过 ${skipped} 步，共 ${total} 步`} />
    <div className="workflow-step-heading">
      {start && end && <p className="workflow-note">{en ? 'Current scope' : '本次范围'} · {workflowStepTitle(locale, start.title)}
        {start.key !== end.key && <> → {workflowStepTitle(locale, end.title)}</>}
      </p>}
      {current && <button type="button" className="workflow-locate" onClick={onLocate}>
        {en ? 'Show step' : '定位步骤'}
      </button>}
    </div>
    {hint && <p className="workflow-note">{hint}</p>}
    {!!stale && <p className="workflow-note">{en
      ? 'An upstream output changed. Earlier versions are still available in artifact history.'
      : '上游成果已更新，待重算步骤的旧版本仍可在成果历史中下载。'}</p>}
  </div>
}
