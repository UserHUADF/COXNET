import type {
  AcceptWorkflowInput, ContinueWorkflowInput, RerunWorkflowInput, SelectWorkflowTopicInput, SkipWorkflowInput,
  StartWorkflowInput, WorkflowRun, WorkflowRunActionInput,
} from './workflow'

type Inputs = {
  start: StartWorkflowInput
  continue: ContinueWorkflowInput
  pause: WorkflowRunActionInput
  cancel: WorkflowRunActionInput
  rerun: RerunWorkflowInput
  accept: AcceptWorkflowInput
  skip: SkipWorkflowInput
  'select-topic': SelectWorkflowTopicInput
}

export type WorkflowCommand = {
  [K in keyof Inputs]: { kind: K; input: Omit<Inputs[K], 'requestId'> }
}[keyof Inputs]

export type WorkflowAttempt = WorkflowCommand & {
  requestId: string
  previousRunId?: string
}

export type RunTarget = Omit<WorkflowRunActionInput, 'requestId'>
export type RerunTarget = Omit<RerunWorkflowInput, 'requestId'>

export function isCurrentTarget(run: WorkflowRun | null, target?: RunTarget | null) {
  return !!run && !!target && run.runId === target.runId && run.revision === target.expectedRevision
}

export function currentAttempt(retry: WorkflowAttempt | null, run: WorkflowRun | null) {
  if (!retry) return null
  if (retry.kind === 'start') return run?.runId === retry.previousRunId ? retry : null
  return isCurrentTarget(run, retry.input) ? retry : null
}

// A start form is locked while its outcome is unknown. For step actions,
// changing a target (e.g. the accepted version) creates a different request.
export function prepareAttempt(command: WorkflowCommand, run: WorkflowRun | null, retry: WorkflowAttempt | null): WorkflowAttempt {
  const previous = currentAttempt(retry, run)
  if (previous && previous.kind === command.kind) {
    if (command.kind === 'start') return previous
    const input = command.input
    if (Object.entries(input).every(([key, value]) => Reflect.get(previous.input, key) === value)
      && Object.keys(previous.input).every((key) => key in input)) return previous
  }
  return { ...command, previousRunId: run?.runId, requestId: crypto.randomUUID() }
}

// Revisions are only comparable inside one run. A successful replay can
// legitimately return an older revision than a poll which just completed.
export function latestRun(current: WorkflowRun | null | undefined, incoming: WorkflowRun | null) {
  if (current && incoming && current.runId === incoming.runId && current.revision > incoming.revision) return current
  return incoming
}

export function isDefiniteRejection(status: number) {
  return status >= 400 && status < 500 && status !== 408 && status !== 429
}
