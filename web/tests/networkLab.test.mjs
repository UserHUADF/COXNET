import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { strFromU8, unzipSync } from 'fflate'
import { examplePath, exampleSettings, matchesNetworkInput, networkBundle, saveNetworkExample } from '../src/networkLab.ts'

const hash = (data) => createHash('sha256').update(data).digest('hex')
const sample = readFileSync(new URL('../../docs/assets/network-example.csv', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
const sha256 = hash(sample)
const versionId = 'version-1'
const file = { path: examplePath, versionId, sha256, size: Buffer.byteLength(sample) }
const fallback = 'data/network-example-' + sha256.slice(0, 12) + '.csv'
const conflict = Object.assign(new Error('Conflict'), { code: 'REVISION_CONFLICT' })

function workspace(files = new Map()) {
  return async (projectId, path, content, base, signal) => {
    assert.equal(projectId, 'project')
    assert.equal(base, '', 'never authorize a replacement')
    assert.equal(signal.aborted, false)
    if (!files.has(path)) files.set(path, { ...file, path, content })
    const saved = files.get(path)
    if (saved.content !== content) throw conflict
    return saved
  }
}

test('the example matches the published input on LF and CRLF checkouts, and repeated loads reuse its version', async () => {
  const save = workspace()
  const { signal } = new AbortController()
  const first = await saveNetworkExample('project', sample.replaceAll('\n', '\r\n'), signal, save)
  assert.equal(first.path, 'data/network-example.csv')
  assert.equal(first.content, sample)
  assert.equal(first, await saveNetworkExample('project', sample, signal, save))
  assert.deepEqual(exampleSettings, { directed: true, weightColumn: '3', timeColumn: '4', timeBins: '6', edgeBudget: '14' })
})

test('conflicting paths preserve user files, including a collision with the fallback name', async () => {
  const { signal } = new AbortController()
  const files = new Map([[examplePath, { content: 'my edges' }]])
  const save = workspace(files)
  const saved = await saveNetworkExample('project', sample, signal, save)
  assert.equal(saved.path, fallback)
  assert.equal(saved, await saveNetworkExample('project', sample, signal, save))
  files.set(fallback, { content: 'more edges' })
  await assert.rejects(saveNetworkExample('project', sample, signal, save), conflict)
  assert.equal(files.get(examplePath).content, 'my edges')
  assert.equal(files.get(fallback).content, 'more edges')
  assert.equal(files.size, 2)
})

test('cancelled or invalid saves never select a stale version or retry unrelated errors', async () => {
  const controller = new AbortController()
  const { signal } = controller
  await assert.rejects(saveNetworkExample('project', sample, signal,
    async () => ({ ...file, content: sample, sha256: '0'.repeat(64) })), /Unexpected example version/)
  let calls = 0
  await assert.rejects(saveNetworkExample('project', sample, signal, async () => {
    calls++
    throw new Error('offline')
  }), /offline/)
  assert.equal(calls, 1)
  const late = async () => {
    calls++
    controller.abort()
    return { ...file, content: sample }
  }
  await assert.rejects(saveNetworkExample('project', sample, signal, late), { name: 'AbortError' })
  await assert.rejects(saveNetworkExample('project', sample, signal, late), { name: 'AbortError' })
  assert.equal(calls, 2)
})

const input = {
  file: { ...file, content: sample },
  directed: true,
  options: { weightColumn: 3, timeColumn: 4, timeBins: 6, edgeBudget: 14 },
  profile: { edges: 35, baselineEligible: true, snapshots: Array(6) },
}

function experimentCSV(settings) {
  return 'series,index,window_start,window_end,metric,value,input_version,input_sha256\n' +
    Object.entries(settings).map(([key, value]) => `graph,,,,${key},${value},${versionId},${sha256}\n`).join('')
}

const result = {
  markdown: '网络实验 · 版本 ' + versionId + ' · SHA-256 ' + sha256 + '\n',
  csv: experimentCSV({ directed: true, weight_column: 3, time_column: 4, requested_bins: 6, actual_bins: 6, edge_budget: 14 }),
  svg: readFileSync(new URL('../../docs/assets/network-example.svg', import.meta.url), 'utf8'),
}

test('download validation rejects mismatched versions, parameters or digests in any result', () => {
  assert.ok(matchesNetworkInput(input, result))
  assert.equal(matchesNetworkInput({ ...input, directed: false }, result), false)
  for (const key of Object.keys(input.options)) {
    assert.equal(matchesNetworkInput({ ...input, options: { ...input.options, [key]: 7 } }, result), false)
  }
  assert.equal(matchesNetworkInput(input, { ...result, csv: result.csv.replace(versionId, 'old') }), false)
  for (const part of ['csv', 'markdown', 'svg']) {
    assert.equal(matchesNetworkInput(input, { ...result, [part]: result[part].replace(sha256, 'old') }), false)
  }
})

test('the reproducible ZIP includes replay settings, output fingerprints and no raw input', async () => {
  const bundle = await networkBundle(input, result)
  assert.deepEqual(bundle, await networkBundle(input, result))
  const files = unzipSync(bundle)
  const expected = { 'network.md': result.markdown, 'network.csv': result.csv, 'network.svg': result.svg }
  assert.deepEqual(Object.keys(files).sort(), ['manifest.json', ...Object.keys(expected)].sort())
  const manifest = JSON.parse(strFromU8(files['manifest.json']))
  assert.equal(manifest.format, 'coxnet.network-experiment/v1')
  assert.deepEqual(manifest.input, { versionId, sha256, bytes: file.size, included: false })
  assert.deepEqual(manifest.request, { networkVersionId: versionId, networkDirected: true, networkOptions: input.options })
  assert.deepEqual(manifest.resolved, { edgeBudget: 14, timeBins: 6, actualTimeBins: 6, baselineEligible: true })
  assert.deepEqual(manifest.outputs, Object.entries(expected).map(([name, data]) => ({
    name, bytes: Buffer.byteLength(data), sha256: hash(data),
  })))
  for (const [name, contents] of Object.entries(expected)) assert.equal(strFromU8(files[name]), contents)
  for (const bytes of Object.values(files)) assert.equal(strFromU8(bytes).includes(sample), false)
})

test('the manifest resolves an omitted budget with the same defaults as the preview', async () => {
  for (const [edges, edgeBudget] of [[8, 1], [39, 3]]) {
    const defaults = { ...input, options: undefined, profile: { edges, baselineEligible: true } }
    const csv = experimentCSV({ directed: true, weight_column: 0, time_column: 0, edge_budget: edgeBudget })
    assert.ok(matchesNetworkInput(defaults, { ...result, csv }))
    const archive = await networkBundle(defaults, { ...result, csv })
    const manifest = JSON.parse(strFromU8(unzipSync(archive)['manifest.json']))
    assert.deepEqual(manifest.request.networkOptions, {})
    assert.deepEqual(manifest.resolved, { edgeBudget, timeBins: 0, actualTimeBins: 0, baselineEligible: true })
  }
})
