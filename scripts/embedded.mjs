import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { mkdtempSync, realpathSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { createInterface } from 'node:readline'
import { gzipSync } from 'node:zlib'

export async function withScratch(test) {
  const parent = realpathSync(tmpdir())
  const scratch = mkdtempSync(join(parent, 'coxnet-verify-'))
  try {
    return await test(scratch)
  } finally {
    assert.equal(dirname(realpathSync(scratch)), parent)
    rmSync(scratch, { recursive: true, maxRetries: 5 })
  }
}

// A fresh loopback port and isolated environment keep machine-specific model
// settings, accounts, working files and other active instances out of the run.
export async function withEmbeddedServer(executable, scratch, dataDir, test) {
  const started = performance.now()
  const server = spawn(executable, ['--listen', '127.0.0.1:0', '--data-dir', dataDir], {
    cwd: scratch,
    env: {
      SystemRoot: process.env.SystemRoot,
      HOME: scratch, USERPROFILE: scratch, TMPDIR: scratch, TMP: scratch, TEMP: scratch,
    },
    stdio: ['ignore', 'ignore', 'pipe'], windowsHide: true,
  })
  const closed = new Promise(resolve => server.once('close', resolve))
  const deadline = setTimeout(() => server.kill('SIGKILL'), 60_000)
  const stop = () => server.kill()
  process.once('SIGINT', stop)
  process.once('SIGTERM', stop)
  try {
    const base = await new Promise((resolve, reject) => {
      server.once('error', reject)
      server.once('close', (code, signal) => reject(new Error('Server stopped before startup: ' + (signal ?? code))))
      createInterface({ input: server.stderr }).on('line', line => {
        const listening = line.match(/Listening at (http:\/\/127\.0\.0\.1:\d+)$/)
        if (listening) resolve(listening[1])
        else console.error(line)
      })
    })
    const health = await get(base, '/api/v1/health')
    assert.equal((await health.json()).status, 'ok')
    return await test({ base, pid: server.pid, startupMs: performance.now() - started })
  } finally {
    stop()
    await closed
    clearTimeout(deadline)
    process.off('SIGINT', stop)
    process.off('SIGTERM', stop)
  }
}

export async function get(base, path) {
  const response = await fetch(base + path, { redirect: 'error', signal: AbortSignal.timeout(5000) })
  assert.equal(response.status, 200, path + ' returned HTTP ' + response.status)
  return response
}

// Include modulepreloads in addition to the entry script. Treat each asset
// as a separate gzip payload, regardless of HTTP transport compression.
export async function initialAssets(base) {
  const html = await (await get(base, '/')).text()
  const assets = new Map([['/index.html', Buffer.from(html)]])
  const links = html.matchAll(/(?:src|href)="(?:\.)?(\/assets\/[\w.-]+\.(?:js|css))"/g)
  for (const [, path] of links) {
    if (!assets.has(path)) assets.set(path, Buffer.from(await (await get(base, path)).arrayBuffer()))
  }
  const scripts = [...assets.keys()].filter(name => name.endsWith('.js'))
  assert.ok(scripts.length && [...assets.keys()].some(name => name.endsWith('.css')), 'Missing embedded JS or CSS')
  const sum = sizes => sizes.reduce((total, size) => total + size, 0)
  return {
    assets,
    jsBytes: sum(scripts.map(name => assets.get(name).length)),
    bytes: sum([...assets.values()].map(data => data.length)),
    gzipBytes: sum([...assets.values()].map(data => gzipSync(data, { level: 6 }).length)),
  }
}
