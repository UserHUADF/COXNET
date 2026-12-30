import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { t, templateLabel, useLocale } from './i18n'
import { archiveWorkflows } from './archiveWorkflows'
import {
  errorMessage, importProjectArchive, previewProjectArchiveImport,
} from './projects'
import type { Project, ProjectArchivePreview } from './projects'

const maxArchiveSize = 64 * 1024 * 1024
const sizeFormat = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 1 })

function formatBytes(bytes: number) {
  if (bytes >= 1_048_576) return `${sizeFormat.format(bytes / 1_048_576)} MiB`
  if (bytes >= 1_024) return `${sizeFormat.format(bytes / 1_024)} KiB`
  return `${bytes} B`
}

export function ProjectArchiveImport({ onImported }: { onImported: (project: Project) => void }) {
  const locale = useLocale()
  const en = locale === 'en'
  const id = useId()
  const [file, setFile] = useState<File>()
  const [requestId, setRequestId] = useState<string>()
  const [preview, setPreview] = useState<ProjectArchivePreview>()
  const history = useMemo(() => archiveWorkflows(preview?.artifacts ?? [], preview?.templateId === 'complex_network'), [preview])
  const [busy, setBusy] = useState<'preview' | 'import'>()
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const active = useRef<AbortController | null>(null)

  useEffect(() => () => active.current?.abort(), [])

  async function handlePreview(selected?: File) {
    const target = selected ?? file
    if (!target || active.current) return
    if (target.size > maxArchiveSize) {
      setError(en ? 'Project archives must be 64 MiB or smaller.' : '项目归档不能超过 64 MiB。')
      return
    }
    const controller = new AbortController()
    active.current = controller
    setBusy('preview')
    setError('')
    setNotice('')
    setPreview(undefined)
    try {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30_000)])
      const data = await previewProjectArchiveImport(target, signal)
      if (!controller.signal.aborted) {
        setPreview(data)
        // Rechecking the same file after an uncertain response must reuse its import receipt.
        if (!requestId || selected) setRequestId(crypto.randomUUID())
      }
    } catch (cause) {
      if (!controller.signal.aborted) setError(errorMessage(cause))
    } finally {
      active.current = null
      if (!controller.signal.aborted) setBusy(undefined)
    }
  }

  async function handleImport() {
    if (!file || !preview || active.current) return
    const reqId = requestId ?? crypto.randomUUID()
    if (!requestId) setRequestId(reqId)
    const controller = new AbortController()
    active.current = controller
    setBusy('import')
    setError('')
    setNotice('')
    try {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(60_000)])
      const result = await importProjectArchive(file, reqId, signal)
      if (controller.signal.aborted) return
      const title = result.project.displayName || result.project.title
      setNotice(en
        ? `Imported “${title}” with ${result.importedMaterials} materials, ${result.importedFiles} file versions, ${result.importedCitations} sources and ${result.artifactCount} artifacts.`
        : `已导入新项目「${title}」，包含资料 ${result.importedMaterials} 份、文件版本 ${result.importedFiles} 份、文献 ${result.importedCitations} 篇及成果 ${result.artifactCount} 项。`)
      setPreview(undefined)
      setFile(undefined)
      setRequestId(undefined)
      onImported(result.project)
    } catch (cause) {
      if (!controller.signal.aborted) setError(errorMessage(cause))
    } finally {
      active.current = null
      if (!controller.signal.aborted) setBusy(undefined)
    }
  }

  return (
    <details className="project-archive-import">
      <summary>{t(locale, 'section.archiveImport')}</summary>
      <div className="project-archive-import-body">
        <div className="field">
          <label htmlFor={`${id}-file`}>{en ? 'Select a project ZIP (up to 64 MiB)' : '选择单项目归档 ZIP（上限 64 MiB）'}</label>
          <input
            id={`${id}-file`}
            type="file"
            accept=".zip,application/zip"
            disabled={busy !== undefined}
            onChange={(event) => {
              const next = event.currentTarget.files?.[0]
              setFile(next)
              setPreview(undefined)
              setRequestId(undefined)
              setError('')
              setNotice('')
              if (next) void handlePreview(next)
            }}
          />
          <p className="project-management-help">
            {en ? 'Preview checks the manifest and SHA-256 digests. Only confirmation creates a new project.'
              : '预览会校验归档清单与每份对象的 SHA-256 摘要。确认后才会创建独立的新项目。'}
          </p>
        </div>
        <div className="project-management-actions">
          <button
            className="button outline"
            type="button"
            disabled={!file || busy !== undefined}
            onClick={() => void handlePreview()}
          >
            {busy === 'preview' ? t(locale, 'section.archiveVerifying') : t(locale, 'section.archivePreview')}
          </button>
          {preview && (
            <button
              className="button primary"
              type="button"
              disabled={busy !== undefined}
              onClick={() => void handleImport()}
            >
              {busy === 'import' ? (en ? 'Importing…' : '正在导入新项目…') : (en ? 'Import as a new project' : '确认导入为新项目')}
            </button>
          )}
        </div>
        {error && <p className="form-error" role="alert">{error}</p>}
        {notice && <p className="project-management-help" role="status">{notice}</p>}
        {preview && (
          <div className="project-archive-preview" role="region" aria-label={en ? 'Archive preview' : '归档导入预览'}>
            <dl className="project-archive-meta">
              <div><dt>{en ? 'Project' : '项目题目'}</dt><dd dir="auto">{preview.title}</dd></div>
              {preview.displayName && <div><dt>{en ? 'Display name' : '显示名'}</dt><dd dir="auto">{preview.displayName}</dd></div>}
              <div><dt>{en ? 'Template' : '项目模板'}</dt><dd>{templateLabel(locale, preview.templateId)}</dd></div>
              <div><dt>{en ? 'Total size' : '对象总大小'}</dt><dd>{formatBytes(preview.totalBytes)}</dd></div>
            </dl>
            {history.runs > 0 && <p className="project-management-help" role="status">
              {en ? `Read-only history of ${history.runs} runs. Start a new run to recompute.`
                : `将导入 ${history.runs} 轮只读记录。需要重新计算时，请开始新一轮。`}
              {history.figures > 0 && (en ? ` ${history.figures} baseline versions include CSV and SVG data.`
                : ` 有 ${history.figures} 份基线可恢复 CSV 和 SVG。`)}
              {history.reportOnly > 0 && (en ? ` ${history.reportOnly} baseline versions only include a report.`
                : ` 有 ${history.reportOnly} 份基线仅含报告。`)}
              {history.stale > 0 && (en ? ` ${history.stale} steps have no current output.`
                : ` 有 ${history.stale} 步的最新成果已失效。`)}
            </p>}
            <div className="project-archive-lists">
              <div>
                <strong>{en ? 'Materials' : '项目资料'} · {preview.materials.length}</strong>
                {preview.materials.length === 0 ? <p className="project-management-help">{en ? 'No materials' : '无资料'}</p> : (
                  <ul>
                    {preview.materials.map((item, idx) => (
                      <li key={`${item.name}-${item.sha256}-${idx}`}>
                        <bdi>{item.name}</bdi>（{formatBytes(item.size)}，SHA-256 <code>{item.sha256.slice(0, 8)}</code>）
                      </li>
                    ))}
                  </ul>
                )}
              </div>
              <div>
                <strong>{en ? 'Workspace file versions' : '工作区文件版本'} · {preview.workspaceFiles.length}</strong>
                {preview.workspaceFiles.length === 0 ? <p className="project-management-help">{en ? 'No files' : '无工作区文件'}</p> : (
                  <ul>
                    {preview.workspaceFiles.map((item, idx) => (
                      <li key={`${item.path}-${item.sha256}-${idx}`}>
                        <code>{item.path}</code>（{formatBytes(item.size)}
                        {item.latest ? (en ? ', current' : '，当前版本') : (en ? ', historical' : '，历史版本')}）
                      </li>
                    ))}
                  </ul>
                )}
              </div>
              <div>
                <strong>{en ? 'Verified sources' : '已核验文献'} · {preview.citations.length}</strong>
                {preview.citations.length === 0 ? <p className="project-management-help">{en ? 'No sources' : '无已核验文献'}</p> : (
                  <ul>
                    {preview.citations.map((item) => (
                      <li key={item.doi}>
                        <code>{item.doi}</code>{item.title ? ` · ${item.title}` : ''}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
              <div>
                <strong>{en ? 'Workflow artifacts' : '工作流成果清单'} · {history.rows.length}</strong>
                {history.rows.length === 0 ? <p className="project-management-help">{en ? 'No artifacts' : '无旧成果'}</p> : (
                  <ul>
                    {history.rows.map(({ artifact: item, ordinal, older, stale, baseline }, idx) => (
                      <li key={`${item.runId}-${item.stepKey}-${idx}`}>
                        {history.runs > 1 && (en ? `Run ${ordinal} · ` : `第 ${ordinal} 轮 · `)}
                        <bdi>{item.name}</bdi> · {formatBytes(item.size)} · <code>{item.stepKey}</code>
                        {older && (en ? ' · Older version' : ' · 历史版本')}
                        {stale && (en ? ' · Stale' : ' · 已失效')}
                        {baseline && (item.networkResult ? ' · CSV / SVG' : en ? ' · Report only' : ' · 仅报告')}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </div>
          </div>
        )}
      </div>
    </details>
  )
}
