// Build a portable Windows x64 workbench from a checkout with web dependencies.
// Never enumerate the working directory for packaging. It can hold private data.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../', import.meta.url))
const web = join(root, 'web')
const dist = join(root, 'dist')
const { zipSync, unzipSync } = createRequire(join(web, 'package.json'))('fflate')
const run = { stdio: 'inherit', windowsHide: true }
const digest = bytes => createHash('sha256').update(bytes).digest('hex')
const text = name => readFileSync(join(root, name), 'utf8').replaceAll('\r\n', '\n')
const crlf = source => Buffer.from(source.replaceAll('\n', '\r\n'))

execFileSync(process.execPath, ['node_modules/typescript/bin/tsc', '--noEmit'], { ...run, cwd: web })
execFileSync(process.execPath, ['node_modules/vite/bin/vite.js', 'build'], { ...run, cwd: web })
mkdirSync(dist, { recursive: true })
const binary = join(dist, 'research-agent.exe')
execFileSync('go', ['build', '-tags', 'embedweb', '-buildvcs=false', '-trimpath',
  '-ldflags', '-s -w', '-o', binary, './cmd/research-agent'], {
  ...run, cwd: root,
  env: { ...process.env, GOOS: 'windows', GOARCH: 'amd64', CGO_ENABLED: '0' },
})

const launcher = [
  '@echo off',
  'setlocal',
  'pushd "%~dp0" || exit /b 1',
  'echo COXNET - Provena',
  'echo Once listening, open http://127.0.0.1:8080 in your browser.',
  'echo Keep this window open. Press Ctrl+C to stop.',
  '".\\research-agent.exe" --listen 127.0.0.1:8080 --data-dir ".\\data"',
  'set "result=%errorlevel%"',
  'if not "%result%"=="0" pause',
  'popd',
  'exit /b %result%',
  '',
].join('\n')
const files = {
  'research-agent.exe': readFileSync(binary),
  'start.cmd': crlf(launcher),
  'README.txt': crlf('\uFEFF' + text('docs/windows-quickstart.md')),
  'network-example.csv': Buffer.from(text('docs/assets/network-example.csv')),
}
files['SHA256SUMS.txt'] = crlf(Object.entries(files).map(([name, bytes]) => digest(bytes) + '  ' + name).join('\n') + '\n')
const archive = zipSync(files, { level: 6, mtime: new Date(1980, 0, 1) })
const unpacked = unzipSync(archive)
assert.deepEqual(Object.keys(unpacked).sort(), Object.keys(files).sort())
for (const [name, bytes] of Object.entries(files)) assert.equal(digest(unpacked[name]), digest(bytes), name)

const name = 'COXNET-Windows-x64.zip'
writeFileSync(join(dist, name), archive)
const checksum = digest(archive) + '  ' + name + '\n'
writeFileSync(join(dist, name + '.sha256'), checksum)
console.log('\nVerified package: ' + checksum.trim())
