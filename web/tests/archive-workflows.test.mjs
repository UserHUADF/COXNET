import assert from 'node:assert/strict'
import { test } from 'node:test'
import { archiveWorkflows } from '../src/archiveWorkflows.ts'

test('project preview distinguishes older results from steps with no current output', () => {
  const items = [
    { runId: 'a', stepKey: 'baseline', superseded: true, networkResult: {} },
    { runId: 'b', stepKey: 'baseline', superseded: true, networkResult: {} },
    { runId: 'a', stepKey: 'baseline', networkResult: {} },
    { runId: 'a', stepKey: 'discussion', superseded: true },
  ]
  const preview = archiveWorkflows(items, true)
  assert.equal(preview.runs, 2)
  assert.equal(preview.stale, 2)
  assert.equal(preview.figures, 3)
  assert.equal(preview.reportOnly, 0)
  assert.deepEqual(preview.rows.map(row => [row.ordinal, row.older, row.stale]), [
    [1, true, false], [2, false, true], [1, false, false], [1, false, true],
  ])
})

test('older report-only archives group anonymous versions and keep other templates separate', () => {
  const items = [{ runId: '', stepKey: 'baseline' }, { runId: ' ', stepKey: 'baseline' }]
  const preview = archiveWorkflows(items, true)
  assert.equal(preview.reportOnly, 2)
  assert.equal(preview.runs, 1)
  assert.equal(preview.stale, 0)
  assert.deepEqual(preview.rows.map(row => row.older), [true, false])
  assert.equal(archiveWorkflows(items, false).reportOnly, 0)
  assert.equal(archiveWorkflows([], true).runs, 0)
})
