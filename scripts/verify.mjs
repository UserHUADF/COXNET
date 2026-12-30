// Local and CI verification. Invoke from a checkout with Go, Node and pnpm on PATH.
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { get, initialAssets, withEmbeddedServer, withScratch } from './embedded.mjs'
import { verifyOfflineWorkflow } from './smoke-workflow.mjs'

const root = fileURLToPath(new URL('../', import.meta.url))
const web = join(root, 'web')
const options = { cwd: root, stdio: 'inherit', windowsHide: true }
const exportExample = process.argv.includes('--example')
if (process.argv.slice(2).some(arg => arg !== '--example')) {
  throw new Error('Usage: node scripts/verify.mjs [--example]')
}

function run(command, cwd = root) {
  console.log('\n> ' + command)
  // Only literal commands go through the shell so Windows can resolve pnpm.cmd.
  const { error, status } = spawnSync(command, { ...options, cwd, shell: true })
  if (error) throw error
  if (status !== 0) process.exit(status ?? 1)
}

async function verifyEmbedded({ base }) {
  console.log('\n> Checking embedded assets and local API')
  const templates = await (await get(base, '/api/v1/templates')).json()
  const network = templates.items.find(template => template.id === 'complex_network')
  assert.equal(network?.steps.find(step => step.key === 'dataset')?.requiresModel, false)
  const { assets, gzipBytes } = await initialAssets(base)
  console.log('Initial HTML, JS and CSS: ' + gzipBytes + ' bytes (gzip)')
  assert.ok(gzipBytes <= 450 * 1024, 'Exceeded first-load budget of 450 KiB gzip')
  for (const path of ['/pdf-resources/version.json', '/sw.js']) {
    assets.set(path, Buffer.from(await (await get(base, path)).arrayBuffer()))
  }
  for (const [path, bytes] of assets) {
    assert.ok(readFileSync(join(web, 'dist', path)).equals(bytes), 'Embedded asset differs: ' + path)
  }
  return verifyOfflineWorkflow(base)
}

run('pnpm install --frozen-lockfile', web)
run('pnpm run typecheck', web)
run('pnpm run test', web)
run('pnpm run build', web)
run('go vet ./...')
run('go test -count=1 -timeout=20m ./...')

await withScratch(async scratch => {
  const executable = join(scratch, process.platform === 'win32' ? 'research-agent.exe' : 'research-agent')
  console.log('\n> Building research-agent with embedded Web assets')
  execFileSync('go', ['build', '-tags', 'embedweb', '-trimpath', '-ldflags', '-s -w',
    '-o', executable, './cmd/research-agent'], options)
  const { verifyRestart, archive } = await withEmbeddedServer(executable, scratch, 'data', verifyEmbedded)
  await withEmbeddedServer(executable, scratch, 'data', verifyRestart)
  if (exportExample) {
    const name = 'COXNET-example-project.zip'
    const out = join(root, 'dist', name)
    mkdirSync(join(root, 'dist'), { recursive: true })
    writeFileSync(out, archive)
    const digest = createHash('sha256').update(archive).digest('hex')
    writeFileSync(out + '.sha256', digest + '  ' + name + '\n')
    console.log('Verified example project: ' + out)
  }
})
console.log('\nCOXNET verification passed.')
