import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { promoteProjectLesson, readProjectHITL, saveProjectHITL } from './executorApi'
import type { HITLMode, ProjectHITLState } from './executorApi'
import { useLocale } from './i18n'
import type { WorkflowRun } from './workflow'
import { WorkflowExecutionTrace } from './WorkflowExecutionTrace'
import './workflowExecutionConsole.css'

type ConsoleProps = { projectId: string; run: WorkflowRun | null | undefined }

const modes: ReadonlyArray<{ id: HITLMode; label: [string, string]; hint: [string, string] }> = [
  {
    id: 'co-pilot', label: ['协同把关', 'Co-pilot'],
    hint: ['按本轮工作流的检查点设置暂停，等待人工确认。',
      'Pause for review at the checkpoints enabled for this run.'],
  },
  {
    id: 'gate-auto', label: ['自动托管', 'Gate-auto'],
    hint: ['跳过模板检查点，检测到异常时智能暂停。若本轮要求逐步确认，该设置仍生效。',
      'Skip template checkpoints and pause on detected issues. Explicit step confirmations still apply.'],
  },
  {
    id: 'step-by-step', label: ['逐步确认', 'Step-by-step'],
    hint: ['每步完成后等待人工确认，再执行下一步。',
      'Wait for approval before moving to each next step.'],
  },
]

const skills = [
  ['academic-paper', '学术论文写作', 'Academic writing'],
  ['section-drafting', '分节撰写与符号管理', 'Section drafting and notation'],
  ['lit-synthesis', '文献综述与验真', 'Literature synthesis and verification'],
  ['manuscript-audit', '盲审与预检', 'Blind review and preflight'],
  ['experiment-design', '实验设计与可复现性', 'Experiment design and reproducibility'],
  ['publication-figure', '科研绘图', 'Publication figures'],
  ['complex-networks', '复杂网络与相变分析', 'Complex networks and phase transitions'],
]

function pauseReason(reason: string | undefined, en: boolean) {
  switch (reason) {
    case 'gate_repair_exhausted':
      return en ? 'The gate still failed after two repair attempts. Review the failed step.'
        : '连续两次修复后仍未通过门禁，请检查失败的步骤。'
    case 'core_claim_refuted':
      return en ? 'A core claim was refuted. Review the claim ledger before proceeding.'
        : '有核心主张被推翻，请检查主张账本后再决定研究方向。'
    case 'review_score_stalled':
      return en ? 'The latest review score did not improve. Compare the last two reviews.'
        : '最近一轮审稿得分没有提高，请对照最近两轮的审稿意见。'
    case 'token_budget_threshold':
      return en ? 'Model calls reached at least 90% of the project limit. Check the remaining budget.'
        : '项目模型调用次数已达到上限的 90% 或以上，请核对剩余额度。'
    default:
      return en ? 'Review the project and its latest step before continuing.' : '请先核对项目和最近的执行步骤。'
  }
}

function withTimeout(signal: AbortSignal) {
  return AbortSignal.any([signal, AbortSignal.timeout(15000)])
}

// A write belongs to the mounted project. Do not silently retry a mutation
// after a network error: the server may already have applied it.
function useProjectWrite() {
  const active = useRef<AbortController | null>(null)
  const [state, setState] = useState<'idle' | 'saving' | 'saved' | 'error'>('idle')
  useEffect(() => () => active.current?.abort(), [])

  async function save<T>(write: (signal: AbortSignal) => Promise<T>) {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setState('saving')
    try {
      const result = await write(withTimeout(controller.signal))
      if (controller.signal.aborted) return
      setState('saved')
      return result
    } catch {
      if (!controller.signal.aborted) setState('error')
    } finally {
      active.current = null
    }
  }
  return { save, state, saving: state === 'saving', clear: () => setState('idle') }
}

function ReviewMode({ projectId, run }: ConsoleProps) {
  const en = useLocale() === 'en'
  const id = useId()
  const read = useRef<AbortController | null>(null)
  const [hitl, setHitl] = useState<ProjectHITLState | null>(null)
  const [readError, setReadError] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const { save, state, saving } = useProjectWrite()

  useEffect(() => {
    if (saving) return
    const controller = new AbortController()
    read.current = controller
    readProjectHITL(projectId, withTimeout(controller.signal))
      .then((value) => {
        if (controller.signal.aborted) return
        if (value.projectId !== projectId || !modes.some(({ id }) => id === value.mode)) {
          setReadError(true)
          return
        }
        setHitl(value)
        setReadError(false)
      })
      .catch(() => { if (!controller.signal.aborted) setReadError(true) })
    return () => controller.abort()
  }, [projectId, run?.runId, run?.status, run?.revision, attempt, saving])

  async function change(mode: HITLMode) {
    read.current?.abort()
    const updated = await save(async (signal) => {
      const result = await saveProjectHITL(projectId, mode, signal)
      if (result.projectId !== projectId || result.mode !== mode) throw new Error()
      return result
    })
    if (updated) setHitl(updated)
  }

  const active = readError ? undefined : modes.find(({ id }) => hitl?.mode === id)
  const paused = hitl?.smartPaused && !readError
  return <div className="workflow-hitl-bar" role="group" aria-labelledby={id}>
    <div className="workflow-hitl-header">
      <strong id={id}>{en ? 'Project review mode' : '项目协同模式'}</strong>
      <div className="workflow-hitl-pills">
        {modes.map((mode) => <button key={mode.id} type="button"
          className={`workflow-hitl-pill${active === mode ? ' is-active' : ''}`}
          aria-pressed={active === mode} aria-describedby={paused ? `${id}-notice` : undefined}
          title={mode.hint[en ? 1 : 0]} disabled={saving || !active || active === mode}
          onClick={() => void change(mode.id)}>
          {mode.label[en ? 1 : 0]}
        </button>)}
      </div>
    </div>
    {readError ? <div className="workflow-actions">
      <p className="form-error" role="alert">
        {en ? 'Could not verify the review mode or SmartPause status.' : '无法核对协同模式和智能暂停状态。'}
      </p>
      <button type="button" className="button outline workflow-refresh" onClick={() => setAttempt((n) => n + 1)}>
        {en ? 'Retry' : '重新读取'}
      </button>
    </div> : <p className="workflow-note" role="status">
      {saving ? (en ? 'Saving review mode…' : '正在保存协同模式…')
        : active ? active.hint[en ? 1 : 0] : (en ? 'Checking review mode…' : '正在读取协同模式…')}
    </p>}
    {state === 'error' && <p className="form-error" role="alert">
      {en ? 'Save could not be confirmed. Check the latest mode before retrying.' : '无法确认保存结果，请核对最新模式后重试。'}
    </p>}
    {paused && <div className="workflow-smartpause-banner" role="alert">
      <div>
        <strong>{en ? 'Project SmartPause record' : '项目智能暂停记录'}</strong>
        <p className="workflow-note">{pauseReason(hitl.smartPauseReason, en)}</p>
        <p id={`${id}-notice`} className="workflow-note">
          {en ? 'Changing the mode or acknowledging this record clears it. Neither action resumes a run.'
            : '切换模式或确认后会清除此记录，工作流不会自动继续。'}
        </p>
      </div>
      <button type="button" className="button outline" disabled={saving} onClick={() => void change(hitl.mode)}>
        {en ? 'Acknowledge and keep mode' : '确认并保留当前模式'}
      </button>
    </div>}
    {run?.status === 'PAUSED' && <p className="workflow-note">
      {en ? 'This run is paused. After reviewing it, choose “Continue Incomplete Steps” to resume.'
        : '本轮已暂停。核对后，可点击“继续未完成的步骤”恢复执行。'}
    </p>}
  </div>
}

function LessonForm({ projectId, id }: { projectId: string; id: string }) {
  const en = useLocale() === 'en'
  const [targetSkill, setTargetSkill] = useState(skills[0][0])
  const [summary, setSummary] = useState('')
  const { save, state, saving, clear } = useProjectWrite()
  const ruleSummary = summary.trim()
  const bytes = new TextEncoder().encode(ruleSummary).length
  const valid = bytes > 0 && bytes <= 1024

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!valid || saving) return
    const saved = await save(async (signal) => {
      const receipt = await promoteProjectLesson(projectId, { targetSkill, ruleSummary }, signal)
      if (receipt.projectId !== projectId || receipt.targetSkill !== targetSkill) throw new Error()
      return receipt
    })
    if (saved) setSummary('')
  }

  return <form id={id} className="workflow-promote-box" onSubmit={(event) => void submit(event)}>
    <p className="workflow-note">
      {en ? <>Review <code>research/lessons-learned.md</code> first. Confirming adds this rule to the global skill for all projects. Remove private details.</>
        : <>请先核对 <code>research/lessons-learned.md</code> 并删去敏感信息。确认后，规则将写入全局技能，供所有项目使用。</>}
    </p>
    <div className="model-config-grid">
      <div className="field">
        <label htmlFor={`${id}-skill`}>{en ? 'Global skill' : '目标全局技能'}</label>
        <select id={`${id}-skill`} value={targetSkill} disabled={saving}
          onChange={(e) => { clear(); setTargetSkill(e.currentTarget.value) }}>
          {skills.map(([key, zh, english]) => <option key={key} value={key}>{en ? english : zh} · {key}</option>)}
        </select>
      </div>
      <div className="field">
        <label htmlFor={`${id}-rule`}>{en ? 'Reviewed rule for SKILL.md' : '经审核的通用规则（写入 SKILL.md）'}</label>
        <input id={`${id}-rule`} type="text" value={summary} disabled={saving} required
          aria-describedby={`${id}-bytes`} aria-invalid={bytes > 1024}
          onChange={(e) => { clear(); setSummary(e.currentTarget.value) }} />
        <span id={`${id}-bytes`} className={bytes > 1024 ? 'form-error' : 'workflow-note'}>
          {bytes} / 1024 {en ? 'UTF-8 bytes' : 'UTF-8 字节'}
        </span>
      </div>
    </div>
    <div className="workflow-actions">
      <button type="submit" className="button primary" disabled={saving || !valid}>
        {saving ? (en ? 'Saving…' : '正在写入…') : (en ? 'Confirm and Add to Global Skill' : '确认写入全局技能')}
      </button>
    </div>
    {state === 'saved' && <p className="model-config-saved" role="status">
      {en ? `Rule saved to the global skill “${targetSkill}”.` : `规则已写入全局技能「${targetSkill}」。`}
    </p>}
    {state === 'error' && <p className="form-error" role="alert">
      {en ? 'Save could not be confirmed. Check the project lesson log and the target skill before retrying.'
        : '无法确认写入结果，请核对项目经验记录和目标全局技能后再重试。'}
    </p>}
  </form>
}

export function WorkflowExecutionConsole(props: ConsoleProps) {
  return <ProjectConsole key={props.projectId} {...props} />
}

function ProjectConsole({ projectId, run }: ConsoleProps) {
  const id = useId()
  const en = useLocale() === 'en'
  const [traceOpen, setTraceOpen] = useState(false)
  const [promoteOpen, setPromoteOpen] = useState(false)
  return <div className="workflow-exec-console">
    <ReviewMode projectId={projectId} run={run} />
    <div className="workflow-exec-tools">
      <button type="button" className="button outline" aria-expanded={traceOpen}
        aria-controls={traceOpen ? `${id}-trace` : undefined} onClick={() => setTraceOpen((v) => !v)}>
        {traceOpen ? (en ? 'Hide Execution Trace' : '收起执行轨迹') : (en ? 'View Execution Trace' : '查看执行轨迹')}
      </button>
      <button type="button" className="button outline" aria-expanded={promoteOpen}
        aria-controls={promoteOpen ? `${id}-lesson` : undefined} onClick={() => setPromoteOpen((v) => !v)}>
        {promoteOpen ? (en ? 'Hide Lesson Form' : '收起经验面板') : (en ? 'Add Lesson to Global Skill' : '将项目经验写入全局技能')}
      </button>
    </div>
    {traceOpen && <WorkflowExecutionTrace key={run?.runId} projectId={projectId} run={run} id={`${id}-trace`} />}
    <div hidden={!promoteOpen}>
      <LessonForm projectId={projectId} id={`${id}-lesson`} />
    </div>
  </div>
}
