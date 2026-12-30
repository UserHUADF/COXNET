import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useLocale, workflowStepMessage, workflowStepTitle } from './i18n'
import { errorMessage, ProjectApiError } from './projects'
import { draftMatches, inspectManuscript, manuscriptBytes, projectDraft, saveStepDraft, updateProjectDraft } from './workflowDraft'
import type { DraftTarget } from './workflowDraft'
import { saveText } from './workspace'
import type { FileRecord } from './workspace'

export type DraftControls = {
  draftTarget?: DraftTarget
  setDraftTarget: (target?: DraftTarget) => void
  onSaved: (path: string) => void
}

export function WorkflowDraftEditor({ projectId, target, draftTarget, setDraftTarget, onSaved, pending, preview }: DraftControls & {
  projectId: string
  target: DraftTarget
  pending: boolean
  preview?: (file: FileRecord) => ReactNode
}) {
  const locale = useLocale()
  const en = locale === 'en'
  const id = useId()
  const [draft, setDraft] = useState(() => {
    const previous = projectDraft(projectId)
    return previous && draftMatches(previous.target, target.runId, target.stepKey) ? previous.content : ''
  })
  const [saved, setSaved] = useState<FileRecord>()
  const [saving, setSaving] = useState(false)
  const [discarding, setDiscarding] = useState(false)
  const [error, setError] = useState('')
  const savingRequest = useRef<AbortController | null>(null)
  const { bytes, valid } = inspectManuscript(draft)
  const disabled = pending || saving

  useEffect(() => () => savingRequest.current?.abort(), [])

  function change(content: string) {
    setDraft(content)
    setSaved(undefined)
    setError('')
    setDiscarding(false)
    const next = preview && !content ? undefined : content
    setDraftTarget(updateProjectDraft(projectId, target, next))
  }

  async function save() {
    if (savingRequest.current || disabled || !valid) return
    setError('')
    setDiscarding(false)
    const controller = new AbortController()
    savingRequest.current = controller
    setSaving(true)
    try {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(10_000)])
      const file = await saveStepDraft(projectId, target.stepKey, draft, signal, saveText)
      if (controller.signal.aborted) return
      setSaved(file)
      setDraftTarget(updateProjectDraft(projectId, target))
      onSaved(file.path)
    } catch (error) {
      if (controller.signal.aborted) return
      setError(error instanceof ProjectApiError ? workflowStepMessage(locale, errorMessage(error))
        : en ? 'Could not verify the saved version. Your text is still here. Retry saving.'
          : '保存版本未能核实，正文已保留在输入框中，请重试保存。')
    } finally {
      savingRequest.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  function discard() {
    setDraft('')
    setError('')
    setDiscarding(false)
    setDraftTarget(updateProjectDraft(projectId, target))
  }

  return <>
    {!preview && <p className="workflow-note" role="status">{en
      ? 'The workflow changed. Save the draft for “' + workflowStepTitle(locale, target.stepTitle) + '” separately or discard it. It will not be submitted.'
      : '工作流已变更。请另存或放弃「' + workflowStepTitle(locale, target.stepTitle) + '」的草稿。另存不会验收任何步骤。'}</p>}
    <div className="field">
      <label htmlFor={id}>{en ? 'Draft in Markdown' : 'Markdown 稿件正文'}</label>
      <textarea id={id} rows={7} dir="auto" value={draft} disabled={disabled}
        aria-describedby={id + '-size'} aria-invalid={!!draft && !valid}
        onChange={(event) => change(event.currentTarget.value)} />
    </div>
    <p className="workflow-note" id={id + '-size'}>{bytes} / {manuscriptBytes} {en ? 'bytes' : '字节'} · {en
      ? 'Drafts go to drafts/workflow/. Existing files stay unchanged.'
      : '保存位置为 drafts/workflow/。已有文件不会被覆盖。'}</p>
    {draftTarget && <p className="workflow-note">{en
      ? 'Unsaved text lives only in this tab. Save or discard it before changing the workflow.'
      : '未保存的正文仅暂存在当前标签页，请先保存或放弃草稿，再操作工作流。'}</p>}
    {draft && !valid && <p role="alert" className="form-error">{en
      ? 'Enter non-blank text without NUL characters, up to 32 KiB in UTF-8.'
      : '请填写非空正文，去除空字符，并将 UTF-8 编码后的大小控制在 32 KiB 以内。'}</p>}
    {error && <p role="alert" className="form-error">{error}</p>}
    {saved ? preview?.(saved) : <div className="workflow-actions">
      <button type="button" className="button primary" disabled={!valid || disabled} onClick={() => void save()}>
        {saving ? (en ? 'Saving…' : '正在保存…') : preview ? (en ? 'Save and preview' : '保存并预览')
          : (en ? 'Save to workspace' : '另存到工作区')}
      </button>
      {draftTarget && (discarding ? <>
        <button type="button" className="button outline workflow-cancel-action" disabled={disabled}
          onClick={discard}>{en ? 'Confirm discard' : '确认放弃草稿'}</button>
        <button type="button" className="button outline" disabled={disabled}
          onClick={() => setDiscarding(false)}>{en ? 'Keep editing' : '继续编辑'}</button>
      </> : <button type="button" className="button outline" disabled={disabled}
        onClick={() => setDiscarding(true)}>{en ? 'Discard draft' : '放弃草稿'}</button>)}
    </div>}
  </>
}
