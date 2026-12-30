import type { FileRecord, saveText } from './workspace'

export const manuscriptBytes = 32 * 1024
const encoder = new TextEncoder()

export type DraftTarget = Readonly<{ runId: string; stepKey: string; stepTitle: string }>

// Manuscripts stay in this tab's memory until the author saves or discards.
// Keep the target stable while typing so the whole workflow need not re-render.
const drafts = new Map<string, { target: DraftTarget; content: string }>()

function warnBeforeLeaving(event: BeforeUnloadEvent) {
  event.preventDefault()
  event.returnValue = true
}

export function projectDraft(projectId: string) {
  return drafts.get(projectId)
}

export function draftMatches(target: DraftTarget, runId?: string, stepKey?: string) {
  return target.runId === runId && target.stepKey === stepKey
}

export function updateProjectDraft(projectId: string, target: DraftTarget, content?: string) {
  const previous = drafts.get(projectId)
  if (previous && !draftMatches(previous.target, target.runId, target.stepKey)) return previous.target
  if (content === undefined) {
    drafts.delete(projectId)
    if (!drafts.size && typeof window !== 'undefined') window.removeEventListener('beforeunload', warnBeforeLeaving)
    return undefined
  }
  if (!drafts.size && typeof window !== 'undefined') window.addEventListener('beforeunload', warnBeforeLeaving)
  const current = previous?.target ?? target
  drafts.set(projectId, { target: current, content })
  return current
}

export function inspectManuscript(content: string) {
  const bytes = encoder.encode(content).length
  return { bytes, valid: bytes <= manuscriptBytes && !!content.trim() && !content.includes('\0') }
}

// A save is independent of accepting the step. An empty base digest is an
// atomic create-or-reuse, including after a timeout with an unknown outcome.
export async function saveStepDraft(projectId: string, step: string, content: string,
  signal: AbortSignal, save: typeof saveText): Promise<FileRecord> {
  const { bytes, valid } = inspectManuscript(content)
  if (!valid || !/^[a-zA-Z0-9_-]{1,64}$/.test(step)) throw new Error('Invalid workflow draft')
  const hash = await crypto.subtle.digest('SHA-256', encoder.encode(content))
  const sha = Array.from(new Uint8Array(hash), (value) => value.toString(16).padStart(2, '0')).join('')
  const path = 'drafts/workflow/' + step + '-' + sha.slice(0, 16) + '.md'
  signal.throwIfAborted()
  const result = await save(projectId, path, content, '', signal)
  signal.throwIfAborted()
  if (result.path !== path || result.size !== bytes || result.sha256 !== sha || result.content !== content) {
    throw new Error('Saved manuscript does not match draft')
  }
  return result
}
