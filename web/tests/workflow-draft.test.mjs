import { strict as assert } from 'node:assert'
import { createHash } from 'node:crypto'
import { test } from 'node:test'
import { draftMatches, inspectManuscript, manuscriptBytes, projectDraft, saveStepDraft, updateProjectDraft } from '../src/workflowDraft.ts'

const signal = new AbortController().signal
test('unsaved drafts survive a remount and remain bound to a single project, run and step', () => {
  const target = { runId: 'one', stepKey: 'question', stepTitle: 'Q' }
  const anotherStep = { ...target, stepKey: 'outline' }
  const anotherRun = { ...target, runId: 'two' }
  const first = updateProjectDraft('p', target, 'A')
  assert.equal(updateProjectDraft('p', { ...target }, 'AB'), first)
  assert.equal(projectDraft('q'), undefined)
  updateProjectDraft('q', anotherRun, 'Q')
  assert.equal(projectDraft('p').content, 'AB')
  assert.ok(draftMatches(first, 'one', 'question'))
  assert.equal(draftMatches(first, 'two', 'question'), false)
  assert.equal(draftMatches(first, 'one', 'outline'), false)
  assert.equal(updateProjectDraft('p', anotherStep, 'new'), first)
  assert.equal(updateProjectDraft('p', anotherRun), first)
  assert.equal(projectDraft('p').content, 'AB')
  updateProjectDraft('p', target)
  assert.equal(projectDraft('p'), undefined)
  assert.equal(projectDraft('q').content, 'Q')
  updateProjectDraft('q', anotherRun)
})

test('the unload guard stays active until all open projects have saved or discarded', () => {
  const listeners = new Set()
  const target = { runId: 'run', stepKey: 'results', stepTitle: 'Results' }
  globalThis.window = {
    addEventListener(name, call) { assert.equal(name, 'beforeunload'); listeners.add(call) },
    removeEventListener(name, call) { assert.equal(name, 'beforeunload'); listeners.delete(call) },
  }
  try {
    updateProjectDraft('a', target, 'one')
    updateProjectDraft('b', target, 'two')
    updateProjectDraft('b', target)
    assert.equal(listeners.size, 1)
    const event = { preventDefault() { this.defaultPrevented = true } }
    for (const warn of listeners) warn(event)
    assert.ok(event.defaultPrevented)
    assert.equal(event.returnValue, true)
    updateProjectDraft('a', target)
    assert.equal(listeners.size, 0)
  } finally {
    delete globalThis.window
  }
})
const save = async (id, path, content, base, request) => {
  assert.equal(id, 'P')
  assert.equal(base, '')
  request.throwIfAborted()
  return { path, content, versionId: 'V', size: Buffer.byteLength(content),
    sha256: createHash('sha256').update(content).digest('hex') }
}

test('manuscript limit applies to the stored UTF-8 bytes, including whitespace', () => {
  const text = '网络'.repeat(5461) + '  '
  assert.equal(manuscriptBytes, 32768)
  assert.deepEqual(inspectManuscript(text), { bytes: 32768, valid: true })
  for (const invalid of ['', '\t \n', '\u0000X', text + '\n']) assert.equal(inspectManuscript(invalid).valid, false)
})

test('retries reuse the exact path and mixed-language input without modifying an existing draft', async () => {
  const text = '# 研究假设\n\n示例 A、B 🍃\n'
  const first = await saveStepDraft('P', 'hypothesis', text, signal, save)
  assert.match(first.path, /^drafts\/workflow\/hypothesis-[a-f0-9]{16}\.md$/)
  assert.deepEqual(first, await saveStepDraft('P', 'hypothesis', text, signal, save))
  assert.notEqual(first.path, (await saveStepDraft('P', 'hypothesis', text + ' ', signal, save)).path)
  assert.notEqual(first.path, (await saveStepDraft('P', 'methods', text, signal, save)).path)
  const conflict = Object.assign(new Error(), { code: 'REVISION_CONFLICT' })
  await assert.rejects(saveStepDraft('P', 'methods', text, signal, () => { throw conflict }), conflict)
})

test('invalid, cancelled or unverified drafts cannot become acceptance candidates', async () => {
  let calls = 0
  const count = () => { calls++ }
  await assert.rejects(saveStepDraft('P', '../out', 'x', signal, count))
  await assert.rejects(saveStepDraft('P', 'hypothesis', ' \n', signal, count))
  await assert.rejects(saveStepDraft('P', 'hypothesis', 'x', AbortSignal.abort(), count))
  assert.equal(calls, 0)
  for (const changed of [{ path: 'wrong' }, { size: 5 }, { content: 'y' }, { sha256: 'a'.repeat(64) }]) {
    await assert.rejects(saveStepDraft('P', 'hypothesis', 'x', signal, async (...args) => ({
      ...await save(...args), ...changed,
    })))
  }
  const inFlight = new AbortController()
  await assert.rejects(saveStepDraft('P', 'hypothesis', 'x', inFlight.signal, async (...args) => {
    const result = await save(...args)
    inFlight.abort()
    return result
  }))
})
