import type { ProjectArchiveArtifact } from './projects'

// Mirror the importer's grouping. Early archives may omit both run IDs and
// the superseded flag, in which case only the final version can be current.
export function archiveWorkflows(artifacts: ProjectArchiveArtifact[], networkProject: boolean) {
  const runs = new Map<string, { ordinal: number; last: Map<string, number> }>()
  const entries = artifacts.map((artifact, index) => {
    const id = artifact.runId.trim() || 'archived-run'
    let run = runs.get(id)
    if (!run) {
      run = { ordinal: runs.size + 1, last: new Map() }
      runs.set(id, run)
    }
    run.last.set(artifact.stepKey, index)
    return { run, artifact }
  })
  const rows = entries.map(({ run, artifact }, index) => {
    const older = run.last.get(artifact.stepKey) !== index
    const stale = !older && !!artifact.superseded
    const baseline = networkProject && artifact.stepKey === 'baseline'
    return { artifact, ordinal: run.ordinal, older, stale, baseline }
  })
  return {
    rows, runs: runs.size,
    stale: rows.filter(row => row.stale).length,
    figures: rows.filter(row => row.baseline && row.artifact.networkResult).length,
    reportOnly: rows.filter(row => row.baseline && !row.artifact.networkResult).length,
  }
}
