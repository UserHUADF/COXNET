import assert from 'node:assert/strict'
import { createHash, randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { setTimeout as delay } from 'node:timers/promises'
import { get } from './embedded.mjs'
import { exampleDrafts } from './example-drafts.mjs'

// Exercise the installed HTTP surface using the same public fixture as the UI.
// Only called with the temporary server and empty data directory from verify.mjs.
export async function verifyOfflineWorkflow(base) {
  assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)
  async function send(path, method = 'GET', body, status = 200, headers) {
    const response = await fetch(base + path, { method, headers, body, redirect: 'error', signal: AbortSignal.timeout(5000) })
    assert.equal(response.status, status, [method, path, response.status].join(' '))
    return response
  }
  async function request(path, method, data, status) {
    const response = await send(path, method, data && JSON.stringify(data), status, data && { 'Content-Type': 'application/json' })
    return response.json()
  }

  const project = await request('/api/v1/projects', 'POST', {
    requestId: randomUUID(), templateId: 'complex_network', title: '合成网络教学示例 · 删去一条边，为什么会分出五个节点？',
  }, 201)
  const path = '/api/v1/projects/' + encodeURIComponent(project.projectId)
  const workflow = path + '/workflow'
  const snapshot = await request(workflow)
  assert.equal(snapshot.modelConfigured, false)
  assert.equal(snapshot.localRanges, true)
  assert.equal(snapshot.run, null)

  async function save(name, content) {
    const file = await request(path + '/files/text', 'PUT', { path: name, content, baseSha256: '' })
    assert.equal(file.sha256, createHash('sha256').update(content).digest('hex'))
    return file
  }
  const sample = readFileSync(new URL('../docs/assets/network-example.csv', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  const input = await save('data/network-example.csv', sample)
  const networkOptions = { weightColumn: 3, timeColumn: 4, timeBins: 6, edgeBudget: 14 }
  const query = new URLSearchParams({ directed: true, ...networkOptions })
  const profile = await request(workflow + '/network-profile/' + input.versionId + '?' + query)
  assert.deepEqual([profile.events, profile.nodes, profile.edges, profile.totalWeight, profile.snapshots.length],
    [42, 15, 35, 396, 6])
  const network = { networkVersionId: input.versionId, networkDirected: true, networkOptions }
  const result = await request(workflow + '/network-experiment', 'POST', network)
  for (const key of ['markdown', 'csv', 'svg']) assert.ok(result[key].includes(input.sha256), key + ' lacks the input digest')
  const drafts = exampleDrafts(input, result)

  const start = { ...network, requestId: 'verify-start', throughStep: 'dataset' }
  async function settled(initial) {
    let run = initial
    const deadline = Date.now() + 10_000
    while (['QUEUED', 'RUNNING'].includes(run.status) && Date.now() < deadline) {
      await delay(50)
      run = (await request(workflow)).run
    }
    assert.equal(run.runId, initial.runId)
    return run
  }

  let run = await settled(await request(workflow, 'POST', start, 201))
  assert.equal(run.status, 'RANGE_COMPLETED')
  assert.equal(run.acceptStepKey, 'question')
  const replay = await request(workflow, 'POST', start)
  assert.equal(replay.runId, run.runId)
  assert.equal(replay.revision, run.revision)

  assert.equal(run.steps.length, 15)
  for (let index = 1; index < run.steps.length; index++) {
    const step = run.steps[index]
    const target = { requestId: 'verify-' + step.key, runId: run.runId, expectedRevision: run.revision }
    if (step.requiresModel) {
      assert.equal(run.acceptStepKey, step.key)
      assert.ok(drafts[step.key], 'Missing teaching note for ' + step.key)
      const draft = await save('drafts/workflow/' + step.key + '.md', drafts[step.key] + '\n')
      const accept = { ...target, stepKey: step.key, sourceVersionId: draft.versionId }
      run = await request(workflow + '/accept', 'POST', accept)
      assert.equal(run.steps[index].source.sha256, draft.sha256)
      assert.ok(run.acceptedArtifactId)
      const repeated = await request(workflow + '/accept', 'POST', accept)
      assert.equal(repeated.revision, run.revision)
      assert.equal(repeated.acceptedArtifactId, run.acceptedArtifactId)
    } else {
      const queued = await request(workflow + '/continue', 'POST', { ...target, throughStep: step.key }, 202)
      run = await settled(queued)
    }
    assert.equal(run.steps[index].status, 'SUCCEEDED', step.key)
  }
  assert.equal(run.status, 'COMPLETED')
  assert.equal(run.steps.filter(step => step.source).length, 12)
  const check = run.steps.find(step => step.key === 'check')
  const report = await (await send(workflow + '/' + run.runId + '/steps/check/artifacts/' + check.artifactId)).text()
  assert.match(report, /未验收/)
  assert.match(report, /已核验来源/)
  console.log('Offline network experiment, 15 steps, manuscript acceptance and replay passed.')

  async function compareNetworkFiles(path, run) {
    const baseline = run.steps.find(step => step.key === 'baseline')
    assert.ok(baseline.networkResults && baseline.artifactId)
    const prefix = path + '/' + run.runId + '/steps/baseline/artifacts/' + baseline.artifactId
    for (const ext of ['csv', 'svg']) {
      const response = await send(prefix + '/network.' + ext)
      assert.equal(response.headers.get('X-Source-SHA256'), input.sha256)
      assert.ok(Buffer.from(await response.arrayBuffer()).equals(Buffer.from(result[ext])), 'Different ' + ext + ' output')
    }
  }

  await compareNetworkFiles(workflow, run)
  const archive = await (await send(path + '/archive-export', 'POST')).arrayBuffer()
  const importer = '/api/v1/projects/archive-import'
  const headers = { 'Content-Type': 'application/zip' }
  const preview = await (await send(importer + '/preview', 'POST', archive, 200, headers)).json()
  assert.equal(preview.artifacts.length, run.steps.length)
  assert.ok(preview.artifacts.some(artifact => artifact.stepKey === 'baseline' && artifact.networkResult))
  const imported = await (await send(importer, 'POST', archive, 201, { ...headers, 'X-Request-Id': randomUUID() })).json()
  assert.notEqual(imported.project.projectId, project.projectId)
  const copy = '/api/v1/projects/' + encodeURIComponent(imported.project.projectId) + '/workflow'
  const restored = (await request(copy)).run
  assert.equal(restored.status, 'IMPORTED')
  assert.notEqual(restored.runId, run.runId)
  await compareNetworkFiles(copy, restored)
  console.log('Project archive round trip and byte-for-byte CSV and SVG comparison passed.')

  const mode = await request(path + '/hitl', 'PUT', { mode: 'step-by-step' })
  assert.equal(mode.mode, 'step-by-step')
  assert.equal(mode.smartPaused, false)
  // Keep the expected values outside the server process. No request to the
  // restarted process should depend on the previous loopback port or cookies.
  const original = await request(workflow)
  async function verifyRestart({ base: reopened }) {
    const read = async url => (await get(reopened, url)).json()
    assert.deepEqual(await read(workflow), original)
    assert.deepEqual((await read(copy)).run, restored)
    assert.deepEqual(await read(path + '/hitl'), mode)
    const source = original.run.steps.find(step => step.key === 'manuscript').source
    const manuscript = await read(path + '/files/versions/' + encodeURIComponent(source.versionId))
    assert.equal(createHash('sha256').update(manuscript.content).digest('hex'), source.sha256)
    console.log('Restart preserved workflow history, imported results, manuscript and review mode.')
  }
  return { archive: Buffer.from(archive), verifyRestart }
}
