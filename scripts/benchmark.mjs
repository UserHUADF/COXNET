// Run against the local embedded build. Each trial uses disposable data.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { copyFileSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { get, initialAssets, withEmbeddedServer, withScratch } from './embedded.mjs'

function statistics(ms) {
  const sorted = ms.toSorted((a, b) => a - b)
  const rank = p => Number(sorted[Math.ceil(p * sorted.length) - 1].toFixed(2))
  return { count: sorted.length, p50: rank(0.5), p95: rank(0.95), max: rank(1) }
}

function residentBytes(pid) {
  if (process.platform === 'win32') {
    const value = execFileSync('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command',
      '(Get-Process -Id ' + pid + ').WorkingSet64'], { windowsHide: true, encoding: 'utf8' })
    return Number(value.trim())
  }
  if (process.platform === 'linux') {
    const status = readFileSync('/proc/' + pid + '/status', 'utf8')
    return Number(status.match(/^VmRSS:\s+(\d+) kB/m)?.[1]) * 1024
  }
}

async function write(base, path, body, method = 'POST') {
  const response = await fetch(base + '/api/v1/projects' + path, {
    method, redirect: 'error', signal: AbortSignal.timeout(5000),
    headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  })
  assert.ok(response.ok, method + ' ' + path + ' returned HTTP ' + response.status)
  return response.json()
}

const create = (base, key) => write(base, '', { requestId: key, title: 'Benchmark ' + key, templateId: 'paper' })
const save = (base, project, content, baseSha256 = '') =>
  write(base, '/' + project + '/files/text', { path: 'paper/draft.md', content, baseSha256 }, 'PUT')

await withScratch(async scratch => {
  const name = process.platform === 'win32' ? 'research-agent.exe' : 'research-agent'
  const executable = join(scratch, name)
  copyFileSync(new URL('../dist/' + name, import.meta.url), executable)
  const result = { binaryBytes: statSync(executable).size, platform: process.platform }
  const cold = [], existing = [], creates = [], saves = [], lists = []
  for (let i = 0; i < 10; i++) {
    await withEmbeddedServer(executable, scratch, 'empty-' + i, async ({ startupMs }) => cold.push(startupMs))
  }
  let project, current
  await withEmbeddedServer(executable, scratch, 'history', async ({ base }) => {
    project = await create(base, 'history')
    for (let i = 1; i <= 5; i++) current = await save(base, project.projectId, '# Revision ' + i, current?.sha256)
  })
  for (let i = 0; i < 10; i++) {
    await withEmbeddedServer(executable, scratch, 'history', async ({ base, startupMs }) => {
      existing.push(startupMs)
      const path = '/api/v1/projects/' + project.projectId + '/files/text?path=paper%2Fdraft.md'
      const file = await (await get(base, path)).json()
      assert.equal(file.versionId, current.versionId)
      assert.equal(file.content, '# Revision 5')
    })
  }
  await withEmbeddedServer(executable, scratch, 'requests', async ({ base, pid }) => {
    await delay(3000)
    result.idleBytes = residentBytes(pid)
    for (let i = 0; i < 20; i++) {
      const start = performance.now()
      const record = await create(base, 'new-' + i)
      const created = performance.now()
      await save(base, record.projectId, '# Test ' + i)
      const written = performance.now()
      await (await get(base, '/api/v1/projects')).json()
      const listed = performance.now()
      creates.push(created - start)
      saves.push(written - created)
      lists.push(listed - written)
    }
    result.afterRequestsBytes = residentBytes(pid)
    const { assets, jsBytes, bytes, gzipBytes } = await initialAssets(base)
    result.firstLoad = { files: assets.size, jsBytes, bytes, gzipBytes }
  })
  result.milliseconds = {
    empty: statistics(cold), history: statistics(existing), create: statistics(creates),
    save: statistics(saves), list: statistics(lists), combined: statistics([...creates, ...saves, ...lists]),
  }
  console.log(JSON.stringify(result, null, 2))
})
