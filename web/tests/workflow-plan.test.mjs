import assert from 'node:assert/strict'
import test from 'node:test'
import {
  allowsWorkflowCommand, canRunSteps, canSwapSteps, continuationRange, executionRange, launchReadiness,
  localEndpoint, planWorkflow, selectedModels, validateStartFields, workflowActions, workflowProgress,
} from '../src/workflowPlan.ts'
import { currentAttempt, isDefiniteRejection, latestRun, prepareAttempt } from '../src/workflowCommand.ts'

const steps = [
  { key: 'input', requiresModel: false },
  { key: 'write', requiresModel: true, dependsOn: ['input'] },
  { key: 'check', requiresModel: false, optional: true },
]
const offline = { run: null, steps, modelConfigured: false, localRanges: true }
const target = { runId: 'A', expectedRevision: 3 }
const run = (status, statuses, extra = {}) => ({
  runId: 'A', revision: 3, status, scope: { startStep: 'input', endStep: 'check' },
  steps: steps.map((step, index) => ({ ...step, status: statuses[index] ?? 'PENDING' })), ...extra,
})
const command = (kind, fields = {}) => ({ kind, input: { ...target, ...fields } })

test('hard prerequisites and partial or duplicate custom orders cannot silently replace the plan', () => {
  assert.equal(canSwapSteps(steps, -1), false)
  assert.equal(canSwapSteps(steps, 0), false)
  assert.equal(canSwapSteps(steps, 1), true)
  assert.equal(canSwapSteps(steps, 2), false)
  for (const order of [['write', 'input', 'check'], ['input', 'input', 'check'], ['input'], ['input', 'x', 'write']]) {
    const plan = planWorkflow(offline, order, [], '')
    assert.equal(plan.invalidOrder, true)
    assert.equal(plan.stepOrder, undefined)
    assert.equal(allowsWorkflowCommand({ ...offline, modelConfigured: true }, { kind: 'start', input: { stepOrder: order } }), false)
  }
})

test('the launch range follows saved order, optional skips and the chosen endpoint', () => {
  const order = ['check', 'input', 'write']
  const plan = planWorkflow(offline, order, ['check', 'input'], 'input')
  assert.deepEqual(plan.stepOrder, order)
  assert.deepEqual(plan.omitted, ['check'])
  assert.deepEqual(plan.range.selected.map((step) => step.key), ['input'])
  assert.equal(plan.modelCount, 0)
  assert.equal(planWorkflow(offline, order, ['check'], '').modelCount, 1)
  assert.equal(planWorkflow(offline, ['input', 'write', 'check'], [], '').stepOrder, undefined)
})

test('removing an explicit endpoint never expands a short range to the full workflow', () => {
  const plan = planWorkflow(offline, ['input', 'check', 'write'], ['check'], 'check')
  assert.equal(plan.range.throughStep, 'check')
  assert.equal(plan.range.valid, false)
  assert.deepEqual(plan.range.selected, [])
  assert.equal(localEndpoint(offline, plan.range), undefined)
  assert.equal(canRunSteps({ ...offline, modelConfigured: true }, plan.range.selected), false)
  assert.equal(executionRange([], '').valid, false)
})

test('only model steps carry step-specific model choices', () => {
  const choices = new Map([['input', 'default'], ['write', 'workflow'], ['old', 'default']])
  assert.deepEqual(selectedModels(steps, choices), { write: 'workflow' })
  assert.equal(selectedModels([steps[0]], choices), undefined)
})

test('offline range capability is explicit and only selects the contiguous local prefix', () => {
  const range = executionRange(steps, '')
  assert.equal(localEndpoint(offline, range).key, 'input')
  assert.equal(canRunSteps(offline, range.selected), false)
  assert.equal(localEndpoint(offline, executionRange(steps, 'input')), undefined)
  assert.equal(localEndpoint(offline, executionRange(steps.slice(1), '')), undefined)
  assert.equal(canRunSteps(offline, [steps[0]]), true)
  assert.equal(canRunSteps({ ...offline, localRanges: undefined }, [steps[0]]), false)
  assert.equal(canRunSteps(offline, [{ key: 'input' }]), false)
  assert.equal(localEndpoint({ ...offline, modelConfigured: true }, range), undefined)
  assert.equal(allowsWorkflowCommand(offline, { kind: 'start', input: { throughStep: 'input' } }), true)
  assert.equal(allowsWorkflowCommand(offline, { kind: 'start', input: {} }), false)
})

test('resuming a range uses the requested endpoint and excludes future optional skips', () => {
  const base = run('RANGE_COMPLETED', ['SUCCEEDED', 'SUCCEEDED', 'STALE'])
  assert.equal(allowsWorkflowCommand({ ...offline, run: base }, command('continue')), true)
  const reordered = { ...base, steps: [base.steps[0], base.steps[2], { ...base.steps[1], status: 'STALE' }] }
  assert.equal(allowsWorkflowCommand({ ...offline, run: reordered }, command('continue')), false)
  assert.equal(allowsWorkflowCommand({ ...offline, run: reordered }, command('continue', { throughStep: 'check' })), true)
  const plannedSkip = { ...reordered, skippedSteps: ['check'], steps: reordered.steps.map((s) =>
    s.key === 'check' ? { ...s, status: 'PENDING' } : s) }
  assert.deepEqual(continuationRange(plannedSkip).selected.map((s) => s.key), ['write'])
  assert.equal(allowsWorkflowCommand({ ...offline, run: plannedSkip }, command('continue', { throughStep: 'check' })), false)
})

test('checkpoint, retry and interrupted continuations retain the saved boundary', () => {
  for (const status of ['WAITING_CHECKPOINT', 'INTERRUPTED', 'FAILED', 'PAUSED']) {
    const saved = run(status, ['INTERRUPTED'], { scope: { startStep: 'input', endStep: 'input' } })
    assert.equal(allowsWorkflowCommand({ ...offline, run: saved }, command('continue')), true)
    assert.equal(allowsWorkflowCommand({ ...offline, run: saved }, command('continue', { throughStep: 'input' })), false)
    const full = run(status, ['INTERRUPTED'])
    assert.equal(allowsWorkflowCommand({ ...offline, run: full }, command('continue')), false)
  }
})

test('reruns use the stored step requirement, not the latest template or a stale confirmation', () => {
  const saved = run('COMPLETED', ['SUCCEEDED', 'SUCCEEDED', 'SKIPPED'])
  saved.steps.forEach((step) => { step.rerunnable = true })
  const snapshot = { ...offline, run: saved, steps: [] }
  assert.equal(allowsWorkflowCommand(snapshot, command('rerun', { stepKey: 'input' })), true)
  assert.equal(allowsWorkflowCommand(snapshot, command('rerun', { stepKey: 'write' })), false)
  assert.equal(allowsWorkflowCommand(snapshot, command('rerun', { stepKey: 'check', expectedRevision: 2 })), false)
  assert.equal(allowsWorkflowCommand(snapshot, command('rerun', { stepKey: 'input', runId: 'B' })), false)
})

test('workflow progress separates completed, skipped, stale and terminal steps', () => {
  const active = run('RUNNING', ['SKIPPED', 'RUNNING', 'STALE'])
  const progress = workflowProgress(active)
  assert.equal(progress.completed, 0)
  assert.equal(progress.skipped, 1)
  assert.equal(progress.stale, 1)
  assert.equal(progress.current.key, 'write')
  for (const status of ['COMPLETED', 'CANCELLED', 'IMPORTED']) {
    const final = run(status, ['SUCCEEDED'])
    assert.equal(workflowProgress(final).current, undefined)
    assert.equal(workflowActions(final).canStart, true)
    assert.equal(workflowActions(final).canCancel, false)
  }
})

test('a superseded optional result stays in history when the original skip plan still applies', () => {
  const saved = run('RANGE_COMPLETED', ['SUCCEEDED', 'STALE', 'STALE'], { skippedSteps: ['check'] })
  assert.deepEqual(continuationRange(saved).selected.map((s) => s.key), ['write'])
  assert.equal(continuationRange(saved, 'check').valid, false)
  assert.equal(workflowProgress(saved).stale, 1)
  const retried = run('FAILED', ['SUCCEEDED', 'SUCCEEDED', 'FAILED'], { skippedSteps: ['check'] })
  assert.equal(workflowProgress(retried).current.key, 'check')
})

test('source and model budget information stays advisory for local tasks, including legacy snapshots', () => {
  const capped = { ...offline, verifiedSourceCount: 0, maxModelRuns: 2, modelRunsUsed: 3 }
  assert.deepEqual(launchReadiness(capped, 'complex_network', 0), { callsLeft: 0, lowBudget: false, missingSources: false })
  assert.deepEqual(launchReadiness(capped, 'literature_review', 1), { callsLeft: 0, lowBudget: true, missingSources: true })
  assert.equal(launchReadiness({ ...capped, maxModelRuns: 0 }, 'paper', 1).lowBudget, false)
  assert.equal(launchReadiness(offline, 'literature_review', 3).missingSources, false)
})

test('UTF-8 text sizes, nulls and numeric bounds are checked for the active template', () => {
  const fields = { targetPaperCount: '10', maxStepRetries: '1', paperOutline: '稿'.repeat(5461) + 'x', topicRequirements: 'a'.repeat(4096) }
  assert.equal(validateStartFields('paper', fields).invalidOutline, false)
  assert.equal(validateStartFields('complex_network', { ...fields, paperOutline: fields.paperOutline + 'x' }).invalidOutline, true)
  assert.equal(validateStartFields('paper', { ...fields, paperOutline: 'a\0b' }).invalidOutline, true)
  assert.equal(validateStartFields('topic', fields).invalidRequirements, false)
  assert.equal(validateStartFields('topic', { ...fields, topicRequirements: fields.topicRequirements + '核' }).invalidRequirements, true)
  assert.equal(validateStartFields('literature_review', fields).invalidTarget, false)
  assert.equal(validateStartFields('literature_review', { ...fields, targetPaperCount: '80.5' }).invalidTarget, true)
  for (const n of ['', '0', '1.5', '6']) assert.equal(validateStartFields('paper', { ...fields, maxStepRetries: n }).invalidRetries, true)
})

test('acceptance, skip and a scoped topic decision remain available without a model', () => {
  const pending = run('PAUSED', ['SUCCEEDED'], { acceptStepKey: 'write', skipStepKey: 'write' })
  assert.equal(allowsWorkflowCommand({ ...offline, run: pending }, command('accept', { stepKey: 'write' })), true)
  assert.equal(allowsWorkflowCommand({ ...offline, run: pending }, command('skip', { stepKey: 'check' })), false)
  const topic = run('WAITING_TOPIC_CHOICE', [], { scope: { endStep: 'shortlist' }, topicChoice: { candidates: [{ number: 2 }] } })
  assert.equal(allowsWorkflowCommand({ ...offline, run: topic }, command('select-topic', { candidateNumber: 2 })), true)
  assert.equal(allowsWorkflowCommand({ ...offline, run: topic }, command('select-topic', { candidateNumber: 1 })), false)
})

test('ambiguous submissions replay the original request, while changed targets get a fresh ID', () => {
  const start = prepareAttempt({ kind: 'start', input: { modelId: 'default', paper: { outline: 'A' } } }, null, null)
  assert.equal(prepareAttempt({ kind: 'start', input: { modelId: 'workflow' } }, null, start), start)
  assert.equal(currentAttempt(start, run('COMPLETED', [])), null)
  const saved = run('PAUSED', ['SUCCEEDED'])
  const accept = command('accept', { stepKey: 'write', sourceVersionId: 'v1' })
  const first = prepareAttempt(accept, saved, null)
  assert.equal(prepareAttempt(accept, saved, first), first)
  const changed = command('accept', { stepKey: 'write', sourceVersionId: 'v2' })
  assert.notEqual(prepareAttempt(changed, saved, first).requestId, first.requestId)
  assert.equal(currentAttempt(first, { ...saved, revision: 4 }), null)
  for (const status of [0, 200, 408, 429, 500, 502]) assert.equal(isDefiniteRejection(status), false)
  for (const status of [400, 403, 409, 422]) assert.equal(isDefiniteRejection(status), true)
})

test('a late poll cannot regress a revision or suppress the next run', () => {
  const current = run('RUNNING', ['SUCCEEDED', 'RUNNING'])
  const earlier = { ...current, revision: 2 }
  const next = { ...current, runId: 'B', revision: 1 }
  assert.equal(latestRun(current, earlier), current)
  assert.equal(latestRun(current, next), next)
  assert.equal(latestRun(null, current), current)
})
