import { zipSync } from 'fflate'
import type { NetworkExperiment, NetworkOptions, NetworkProfile } from './workflow'
import type { FileRecord, saveText } from './workspace'

export const examplePath = 'data/network-example.csv'
export const exampleSettings = {
  directed: true, weightColumn: '3', timeColumn: '4', timeBins: '6', edgeBudget: '14',
} as const

const encoder = new TextEncoder()

async function sha256(bytes: Uint8Array<ArrayBuffer>) {
  if (!globalThis.crypto?.subtle) return undefined
  const hash = await crypto.subtle.digest('SHA-256', bytes)
  return Array.from(new Uint8Array(hash), (value) => value.toString(16).padStart(2, '0')).join('')
}

// An empty base digest means create or reuse identical bytes. The server checks
// it atomically, including when two tabs load the same example concurrently.
export async function saveNetworkExample(projectId: string, example: string, signal: AbortSignal, save: typeof saveText) {
  // Only the embedded CSV is normalized, matching the published figure on Windows.
  const content = example.replaceAll('\r\n', '\n')
  const bytes = encoder.encode(content)
  const digest = await sha256(bytes)
  const write = async (path: string) => {
    signal.throwIfAborted()
    const saved = await save(projectId, path, content, '', signal)
    signal.throwIfAborted()
    if (saved.path !== path || saved.content !== content || saved.size !== bytes.length || (digest && saved.sha256 !== digest)) {
      throw new Error('Unexpected example version')
    }
    return saved
  }
  try {
    return await write(examplePath)
  } catch (error) {
    if ((error as { code?: string } | null)?.code !== 'REVISION_CONFLICT') throw error
    return write('data/network-example-' + (digest?.slice(0, 12) ?? 'demo') + '.csv')
  }
}

export function removalBudget(edges: number, options?: NetworkOptions) {
  return options?.edgeBudget || Math.max(1, Math.floor(edges / 10))
}

export interface ExperimentInput {
  file: FileRecord
  directed: boolean
  options?: NetworkOptions
  profile: NetworkProfile
}

function resolvedSettings({ options, profile }: ExperimentInput) {
  return {
    edgeBudget: removalBudget(profile.edges, options),
    timeBins: options?.timeColumn ? options.timeBins || 6 : 0,
    actualTimeBins: profile.snapshots?.length ?? 0,
    baselineEligible: profile.baselineEligible,
  }
}

// Reject mismatched responses before labelling any download with this input.
// A version can be rerun with different settings, all recorded by the CSV writer.
export function matchesNetworkInput(input: ExperimentInput, result: NetworkExperiment) {
  const { file, directed, options } = input
  const { edgeBudget, timeBins, actualTimeBins } = resolvedSettings(input)
  const summary = (key: string, value: number | boolean) =>
    result.csv.includes(`\ngraph,,,,${key},${value},${file.versionId},${file.sha256}\n`)
  return result.svg.includes(file.sha256) && result.markdown.includes(file.sha256)
    && summary('directed', directed) && summary('edge_budget', edgeBudget)
    && summary('weight_column', options?.weightColumn ?? 0) && summary('time_column', options?.timeColumn ?? 0)
    && (!timeBins || (summary('requested_bins', timeBins) && summary('actual_bins', actualTimeBins)))
}

export async function networkBundle(input: ExperimentInput, result: NetworkExperiment) {
  const { file, directed, options } = input
  const outputs = {
    'network.md': encoder.encode(result.markdown),
    'network.csv': encoder.encode(result.csv),
    'network.svg': encoder.encode(result.svg),
  }
  const manifest = {
    format: 'coxnet.network-experiment/v1',
    input: { versionId: file.versionId, sha256: file.sha256, bytes: file.size, included: false },
    // This object can be passed to the same project's network-experiment endpoint.
    request: { networkVersionId: file.versionId, networkDirected: directed, networkOptions: options ?? {} },
    resolved: resolvedSettings(input),
    outputs: await Promise.all(Object.entries(outputs).map(async ([name, bytes]) => ({
      name, bytes: bytes.length, sha256: await sha256(bytes),
    }))),
  }
  // Keep timestamps stable so identical results produce identical archives.
  return zipSync({
    'manifest.json': encoder.encode(JSON.stringify(manifest, null, 2) + '\n'),
    ...outputs,
  }, { level: 6, mtime: new Date(1980, 0, 1) })
}
