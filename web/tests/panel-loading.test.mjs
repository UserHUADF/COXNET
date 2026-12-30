import assert from 'node:assert/strict'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'

test('the shell, project and docked chat do not pull in unvisited panels', async () => {
  // Inspect the generated dependency graph in memory, without copying PDF assets or writing dist.
  const { output } = await build({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    logLevel: 'silent',
    build: { write: false },
  })
  const chunks = new Map(output.filter((item) => item.type === 'chunk').map((chunk) => [chunk.fileName, chunk]))
  const dependencies = new Map()

  function staticImports(file, chain = []) {
    if (dependencies.has(file)) return dependencies.get(file)
    assert.ok(!chain.includes(file), `Static import cycle in ${[...chain, file].join(' -> ')}`)
    const imports = new Set([file])
    for (const name of chunks.get(file).imports) {
      if (!chunks.has(name)) continue
      for (const dependency of staticImports(name, [...chain, file])) imports.add(dependency)
    }
    dependencies.set(file, imports)
    return imports
  }

  function chunkOf(component) {
    const path = `/src/${component}.tsx`
    const chunk = [...chunks.values()].find((item) => item.moduleIds.some((id) => id.endsWith(path)))
    assert.ok(chunk, `No output chunk for ${component}`)
    return chunk.fileName
  }

  for (const file of chunks.keys()) staticImports(file)
  function assertDeferred(parent, panels) {
    const reachable = staticImports(chunkOf(parent))
    for (const panel of panels) {
      assert.ok(!reachable.has(chunkOf(panel)), `${parent} loads ${panel} before it is visited`)
    }
  }

  const domains = ['WorkflowPanel', 'WorkspacePanel', 'MaterialPanel', 'TaskPanel', 'SurveyPanel',
    'DiagramPanel', 'ProjectAdministration']
  assertDeferred('App', ['ProjectDetails', 'ProjectDraftPanel', 'ProjectArchiveImport', 'ModelConnection',
    'ComputeNode', 'WorkspaceBackup', 'WorkspaceComponents', ...domains])
  assertDeferred('ProjectDetails', ['Conversation', ...domains])
  assertDeferred('Conversation', domains)
})
