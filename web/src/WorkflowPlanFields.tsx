import { useId } from 'react'
import { useLocale, workflowStepTitle } from './i18n'
import type { WorkflowModelId, WorkflowSnapshot } from './workflow'
import { canSwapSteps } from './workflowPlan'
import type { executionRange, planWorkflow, WorkflowTemplate } from './workflowPlan'

type Plan = ReturnType<typeof planWorkflow>

export function WorkflowRangeField({ range, disabled, resuming = false, onChange }: {
  range: ReturnType<typeof executionRange>
  disabled: boolean
  resuming?: boolean
  onChange: (step: string) => void
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const id = useId()
  const { steps, valid, throughStep } = range
  const first = steps[0]
  const last = steps.at(-1)
  if (!first || !last) return <p className="form-error" role="alert">
    {en ? 'No steps available. Check the workflow settings or refresh.' : '暂无可运行步骤，请核对设置或刷新工作流。'}
  </p>
  const firstTitle = workflowStepTitle(locale, first.title)
  const lastTitle = workflowStepTitle(locale, last.title)
  return <div className="field">
    <label htmlFor={id}>{en ? 'Run Until Step (Optional)' : '本次终点（可选）'}</label>
    <select id={id} value={throughStep} disabled={disabled}
      aria-invalid={!valid || undefined} aria-describedby={`${id}-help`}
      onChange={(event) => onChange(event.currentTarget.value)}>
      {!valid && <option value={throughStep} disabled>{en ? 'Choose a new endpoint' : '请重新选择终点'}</option>}
      <option value="">
        {first.key === last.key
          ? (en ? `Run "${lastTitle}" only` : `仅运行「${lastTitle}」`)
          : (en ? `Run through final step "${lastTitle}"` : `运行至最后一步「${lastTitle}」`)}
      </option>
      {steps.filter((step) => step.key !== last.key || step.key === throughStep).map((step) => {
        const title = workflowStepTitle(locale, step.title)
        return <option key={step.key} value={step.key}>
          {step.key === first.key
            ? (en ? `Run "${title}" only` : `仅运行「${title}」`)
            : (en ? `Run through "${title}"` : `运行至「${title}」`)}
        </option>
      })}
    </select>
    <p className={valid ? 'workflow-note' : 'form-error'} id={`${id}-help`} role={valid ? undefined : 'alert'}>
      {!valid ? (en
        ? 'The selected endpoint is no longer available. Choose another step or restore the skipped step.'
        : '原终点已被跳过或不可用，请重新选择终点，或取消跳过该步骤。')
        : en
          ? `Start with "${firstTitle}".${resuming ? ' Earlier outputs in this run are reused.' : ''}`
          : `从「${firstTitle}」开始。${resuming ? '沿用本轮前面已完成的成果。' : ''}`}
    </p>
  </div>
}

export function WorkflowPlanFields({ templateId, plan, disabled, checkpoints, onOrder, onSkip, onCheckpoints }: {
  templateId: WorkflowTemplate
  plan: Plan
  disabled: boolean
  checkpoints: boolean
  onOrder: (order: string[]) => void
  onSkip: (keys: string[]) => void
  onCheckpoints: (value: boolean) => void
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const { steps, omitted, optional, invalidOrder, stepOrder } = plan
  const reorderable = steps.some((_, index) => canSwapSteps(steps, index))
  const checkpointSteps = steps.filter((step) => step.checkpoint || (templateId === 'complex_network'
    && (step.key === 'protocol' || step.key === 'outline')))
  const checkpointTitles = checkpointSteps.map((step) => workflowStepTitle(locale, step.title)).join(en ? ', ' : '、')
  const checkpointLabel = templateId === 'topic' ? (en ? 'Let me confirm the topic after shortlisting' : '入围后由我确认选题')
    : checkpointTitles ? (en ? `Pause for confirmation after each of these steps: ${checkpointTitles}`
      : `完成「${checkpointTitles}」后${checkpointSteps.length > 1 ? '分别' : ''}等待我确认`)
      : (en ? 'Pause for confirmation at template checkpoints' : '在模板检查点等待我确认')

  function swap(index: number) {
    if (!canSwapSteps(steps, index)) return
    const order = steps.map(({ key }) => key)
    order[index] = steps[index + 1].key
    order[index + 1] = steps[index].key
    onOrder(order)
  }

  return <>
    {invalidOrder && <div className="workflow-actions">
      <p className="form-error" role="alert">{en
        ? 'The step definitions changed. Reset the order before starting.'
        : '步骤或依赖关系已变化，请恢复默认顺序后再启动。'}</p>
      <button className="button outline" type="button" disabled={disabled}
        onClick={() => onOrder([])}>{en ? 'Reset Order' : '恢复默认顺序'}</button>
    </div>}
    <details className="workflow-artifact-history workflow-plan" open={reorderable && steps.length <= 5}>
      <summary>{en ? 'Workflow steps' : '工作流步骤'} · {steps.length}
        {reorderable && (en ? ' · Adjust order' : ' · 可调整顺序')}</summary>
      <div className="workflow-run-history-content">
        {reorderable && <div className="workflow-step-order-header">
          <p className="workflow-note">{en
            ? 'Move independent steps. Required inputs must come first.'
            : '可调整独立步骤。前置步骤必须先完成。'}</p>
          {stepOrder && <button className="button outline" type="button" disabled={disabled}
            onClick={() => onOrder([])}>{en ? 'Reset Order' : '恢复默认顺序'}</button>}
        </div>}
        <ol className="workflow-step-order-list" aria-label={en ? 'Step execution order' : '执行步骤顺序'}>
          {steps.map((step, index) => {
            const title = workflowStepTitle(locale, step.title)
            const skipped = omitted.includes(step.key)
            const dependencies = step.dependsOn?.map((key) => steps.find((item) => item.key === key))
              .map((dep) => dep ? workflowStepTitle(locale, dep.title) : '').filter(Boolean)
            return <li key={step.key} className="workflow-step-order-item" data-step-order-key={step.key}>
              <div className="workflow-step-order-title">
                <span>{index + 1}. {title}{step.optional && (en ? ' (optional)' : '（可选）')}</span>
                <p className="workflow-note">
                  {skipped ? (en ? 'Skipped' : '已设为跳过') : <>
                    {step.requiresModel ? (en ? 'Model' : '模型') : (en ? 'Local' : '本机')}
                    {step.acceptMarkdown && (en ? ' · Accepts Markdown' : ' · 可验收 Markdown')}
                    {checkpoints && checkpointSteps.includes(step) && (en ? ' · Checkpoint' : ' · 确认检查点')}
                  </>}
                  {reorderable && !!dependencies?.length &&
                    (en ? ` · Requires ${dependencies.join(', ')}` : ` · 依赖「${dependencies.join('、')}」`)}
                </p>
              </div>
              {reorderable && <div className="workflow-step-order-controls">
                <button className="button outline" type="button"
                  aria-label={en ? `Move step up: ${title}` : `上移步骤：${title}`}
                  disabled={disabled || invalidOrder || !canSwapSteps(steps, index - 1)}
                  onClick={() => swap(index - 1)}>{en ? 'Up' : '上移'}</button>
                <button className="button outline" type="button"
                  aria-label={en ? `Move step down: ${title}` : `下移步骤：${title}`}
                  disabled={disabled || invalidOrder || !canSwapSteps(steps, index)}
                  onClick={() => swap(index)}>{en ? 'Down' : '下移'}</button>
              </div>}
            </li>
          })}
        </ol>
      </div>
    </details>
    {optional.map((step) => {
      const title = workflowStepTitle(locale, step.title)
      return <label className="workflow-checkpoint" key={step.key}>
        <input type="checkbox" checked={omitted.includes(step.key)} disabled={disabled}
          onChange={(event) => onSkip(event.currentTarget.checked
            ? [...omitted, step.key] : omitted.filter((key) => key !== step.key))} />
        <span>{en ? `Skip "${title}" in this run` : `本轮跳过「${title}」`}</span>
      </label>
    })}
    <label className="workflow-checkpoint">
      <input type="checkbox" checked={checkpoints} disabled={disabled}
        onChange={(event) => onCheckpoints(event.currentTarget.checked)} />
      <span>{checkpointLabel}</span>
    </label>
    <p className="workflow-note">{en
      ? 'This setting applies in Co-Pilot mode. Gate-Auto skips template checkpoints. Step-by-Step pauses after every step.'
      : '此设置适用于协同把关模式。夜间托管会跳过模板检查点，逐步模式会在每一步完成后暂停。'}</p>
  </>
}

export function WorkflowModelFields({ options, selected, steps, choices, disabled, onModel, onStepModel }: {
  options: NonNullable<WorkflowSnapshot['modelOptions']>
  selected: NonNullable<WorkflowSnapshot['modelOptions']>[number]
  steps: WorkflowSnapshot['steps']
  choices: Map<string, WorkflowModelId>
  disabled: boolean
  onModel: (id: WorkflowModelId) => void
  onStepModel: (key: string, model?: WorkflowModelId) => void
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const id = useId()
  if (options.length === 1) return <p className="workflow-note">
    {en ? 'Workflow model' : '工作流模型'} <bdi>{selected.model}</bdi> · {en ? 'Reasoning' : '推理档'} <bdi>{selected.reasoningEffort || (en ? 'Default' : '默认')}</bdi>
  </p>
  const items = options.map(({ id, model, reasoningEffort }) => <option key={id} value={id}>
    {en ? `${model} · Reasoning ${reasoningEffort || 'Default'}` : `${model} · 推理档 ${reasoningEffort || '默认'}`}
  </option>)
  return <>
    <div className="field">
      <label htmlFor={id}>{en ? 'Workflow Model' : '工作流模型'}</label>
      <select id={id} value={selected.id} disabled={disabled} onChange={(event) => {
        const model = options.find(({ id }) => id === event.currentTarget.value)
        if (model) onModel(model.id)
      }}>{items}</select>
    </div>
    {!!steps.length && <details className="workflow-artifact-history">
      <summary>{en ? 'Per-Step Models' : '步骤模型'}</summary>
      <div className="workflow-run-history-content">
        <p className="workflow-note">{en
          ? 'Resuming or rerunning reuses the model choices saved for this run.'
          : '继续运行或重跑时沿用本轮保存的模型选择。'}</p>
        {steps.map((step) => {
          const selectId = `${id}-step-model-${step.key}`
          const title = workflowStepTitle(locale, step.title)
          return <div className="field" key={step.key}>
            <label htmlFor={selectId}>{en ? `Model for ${title}` : `${title}的模型`}</label>
            <select id={selectId} value={choices.get(step.key) ?? ''} disabled={disabled}
              onChange={(event) => onStepModel(step.key, options.find(({ id }) => id === event.currentTarget.value)?.id)}>
              <option value="">{en ? 'Use Workflow Model' : '沿用工作流模型'}</option>
              {items}
            </select>
          </div>
        })}
      </div>
    </details>}
  </>
}
