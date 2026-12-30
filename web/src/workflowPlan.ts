import type { WorkflowCommand } from './workflowCommand'
import type { TemplateId } from './projects'
import type { WorkflowModelId, WorkflowRun, WorkflowSnapshot } from './workflow'

export type WorkflowTemplate = Exclude<TemplateId,
  'freeform' | 'automatic_review' | 'interactive_survey' | 'engineering_project'>

type Step = WorkflowSnapshot['steps'][number]
type RunStep = WorkflowRun['steps'][number]

export function canSwapSteps(steps: Step[], index: number) {
  const first = steps[index]
  const second = steps[index + 1]
  return !!first && !!second && !second.dependsOn?.includes(first.key)
}

function resolveOrder(defaults: Step[], order: string[]) {
  if (!order.length) return defaults
  if (order.length !== defaults.length) return null
  const remaining = new Map(defaults.map((step) => [step.key, step]))
  const steps: Step[] = []
  for (const key of order) {
    const step = remaining.get(key)
    if (!step || step.dependsOn?.some((dependency) => !steps.some((item) => item.key === dependency))) return null
    remaining.delete(key)
    steps.push(step)
  }
  return steps
}

// An explicit endpoint must never turn into an unbounded run because the
// selected step was later skipped, moved or removed by a template update.
export function executionRange(steps: Step[], throughStep: string) {
  const end = throughStep ? steps.findIndex(({ key }) => key === throughStep) : steps.length - 1
  return {
    steps,
    selected: steps.slice(0, end + 1),
    throughStep,
    valid: end >= 0,
  }
}

export function planWorkflow(snapshot: WorkflowSnapshot, order: string[], skipped: string[], throughStep: string) {
  const resolved = resolveOrder(snapshot.steps, order)
  const steps = resolved ?? snapshot.steps
  const custom = steps.some((step, index) => step.key !== snapshot.steps[index].key)
  const optional = steps.filter((step) => step.optional)
  const omitted = optional.map((step) => step.key).filter((key) => skipped.includes(key))
  const range = executionRange(steps.filter((step) => !omitted.includes(step.key)), throughStep)
  return {
    steps, optional, omitted, range,
    stepOrder: custom ? order : undefined,
    invalidOrder: !resolved,
    modelCount: range.selected.filter((step) => step.requiresModel).length,
  }
}

export function selectedModels(steps: Step[], choices: Map<string, WorkflowModelId>) {
  const ids: Record<string, WorkflowModelId> = {}
  for (const step of steps) {
    const id = choices.get(step.key)
    if (id && step.requiresModel) ids[step.key] = id
  }
  return Object.keys(ids).length ? ids : undefined
}

const encoder = new TextEncoder()

export function validateStartFields(template: WorkflowTemplate, fields: {
  targetPaperCount: string
  topicRequirements: string
  paperOutline: string
  maxStepRetries: string
}) {
  const target = Number(fields.targetPaperCount)
  const requirements = fields.topicRequirements.trim()
  const retries = Number(fields.maxStepRetries)
  const validText = (text: string, kib: number) => !text.includes('\0') && encoder.encode(text).length <= kib * 1024
  return {
    target,
    requirements,
    retries,
    invalidTarget: template === 'literature_review' && (!Number.isInteger(target) || target < 10 || target > 80),
    invalidRequirements: template === 'topic' && !validText(requirements, 4),
    invalidOutline: (template === 'paper' || template === 'complex_network') && !validText(fields.paperOutline, 16),
    invalidRetries: !Number.isInteger(retries) || retries < 1 || retries > 5,
  }
}

function remainingSteps(run: WorkflowRun) {
  return run.steps.filter((step) => step.status !== 'SUCCEEDED' && step.status !== 'SKIPPED'
    && !((step.status === 'PENDING' || step.status === 'STALE') && run.skippedSteps?.includes(step.key)))
}

export function workflowProgress(run: WorkflowRun) {
  const count = (status: RunStep['status']) => run.steps.filter((step) => step.status === status).length
  const completed = count('SUCCEEDED')
  const skipped = count('SKIPPED')
  const remaining = remainingSteps(run)
  const stale = remaining.filter((step) => step.status === 'STALE').length
  const active = run.steps.find((step) => ['QUEUED', 'RUNNING', 'CANCELLING'].includes(step.status))
  const finished = run.status === 'COMPLETED' || run.status === 'CANCELLED' || run.status === 'IMPORTED'
  const current = finished ? undefined : active ?? remaining[0]
  return { completed, skipped, stale, remaining, current, total: run.steps.length }
}

// A range continuation can choose a new endpoint. Resuming an interrupted,
// failed, paused or checkpointed scope must respect its saved endpoint.
export function continuationRange(run: WorkflowRun, throughStep = '') {
  const remaining = remainingSteps(run)
  if (run.status === 'RANGE_COMPLETED') return executionRange(remaining, throughStep)
  const end = run.steps.findIndex(({ key }) => key === run.scope.endStep)
  return executionRange(remaining.filter((step) => run.steps.indexOf(step) <= end), '')
}

export function canRunSteps(snapshot: WorkflowSnapshot, steps: Step[]) {
  // Old servers omit localRanges or the step flag. Never infer an offline
  // capability for them, or apply the latest template to a historical run.
  return steps.length > 0 && (snapshot.modelConfigured
    || (snapshot.localRanges === true && steps.every((step) => step.requiresModel === false)))
}

export function localEndpoint(snapshot: WorkflowSnapshot, range: ReturnType<typeof executionRange>) {
  if (!range.valid || snapshot.modelConfigured || !snapshot.localRanges) return undefined
  const firstModel = range.selected.findIndex((step) => step.requiresModel !== false)
  return firstModel > 0 ? range.selected[firstModel - 1] : undefined
}

export function launchReadiness(snapshot: WorkflowSnapshot, template: WorkflowTemplate, modelCount: number) {
  const { maxModelRuns, modelRunsUsed, verifiedSourceCount } = snapshot
  const callsLeft = maxModelRuns && modelRunsUsed !== undefined ? Math.max(0, maxModelRuns - modelRunsUsed) : undefined
  return {
    callsLeft,
    lowBudget: callsLeft !== undefined && modelCount > callsLeft,
    missingSources: template === 'literature_review' && verifiedSourceCount === 0,
  }
}

export function workflowActions(run: WorkflowRun | null) {
  const status = run?.status
  const canStart = !run || status === 'CANCELLED' || status === 'COMPLETED' || status === 'IMPORTED'
  const canPause = status === 'QUEUED' || status === 'RUNNING'
  const canContinue = status === 'RANGE_COMPLETED' || status === 'WAITING_CHECKPOINT'
    || status === 'PAUSED' || status === 'FAILED' || status === 'INTERRUPTED'
  const canSelectTopic = status === 'WAITING_TOPIC_CHOICE'
  return { canStart, canPause, canContinue, canSelectTopic, canCancel: canPause || canContinue || canSelectTopic }
}

export function allowsWorkflowCommand(snapshot: WorkflowSnapshot, command: WorkflowCommand) {
  const { run, modelConfigured } = snapshot
  const actions = workflowActions(run)
  if (command.kind === 'start') {
    const { stepOrder, skippedSteps, throughStep } = command.input
    const plan = planWorkflow(snapshot, stepOrder ?? [], skippedSteps ?? [], throughStep ?? '')
    return actions.canStart && !plan.invalidOrder && canRunSteps(snapshot, plan.range.selected)
  }
  if (!run || run.runId !== command.input.runId || run.revision !== command.input.expectedRevision) return false
  switch (command.kind) {
    case 'pause': return actions.canPause
    case 'cancel': return actions.canCancel
    case 'continue':
      return actions.canContinue && (!command.input.throughStep || run.status === 'RANGE_COMPLETED')
        && canRunSteps(snapshot, continuationRange(run, command.input.throughStep).selected)
    case 'rerun':
      return run.steps.some((step) => step.key === command.input.stepKey && step.rerunnable
        && canRunSteps(snapshot, [step]))
    case 'accept': return run.acceptStepKey === command.input.stepKey
    case 'skip': return run.skipStepKey === command.input.stepKey
    case 'select-topic':
      return actions.canSelectTopic && (modelConfigured || run.scope.endStep === 'shortlist')
        && !!run.topicChoice?.candidates.some(({ number }) => number === command.input.candidateNumber)
  }
}
