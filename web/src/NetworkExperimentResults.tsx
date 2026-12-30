import { useEffect, useRef, useState } from 'react'
import { useLocale } from './i18n'
import { matchesNetworkInput, networkBundle } from './networkLab'
import type { ExperimentInput } from './networkLab'
import { errorMessage } from './projects'
import { runNetworkExperiment } from './workflow'
import type { NetworkExperiment } from './workflow'

type DownloadLinks = { svg: string; csv: string; markdown?: string; zip?: string }

export function NetworkResults({ svg, csv, markdown, zip, archiveName }: DownloadLinks & { archiveName?: string }) {
  const en = useLocale() === 'en'
  return <figure className="network-results">
    <figcaption className="workflow-actions">
      {zip && <a className="button outline" href={zip} download={archiveName}>
        {en ? 'Download experiment ZIP' : '下载实验 ZIP'}
      </a>}
      <a className="workflow-download" href={svg} download="network.svg">{en ? 'Download SVG' : '下载 SVG 图'}</a>
      <a className="workflow-download" href={csv} download="network.csv">{en ? 'Download CSV' : '下载 CSV 数据'}</a>
      {markdown && <a className="workflow-download" href={markdown} download="network.md">{en ? 'Download Markdown report' : '下载 Markdown 报告'}</a>}
    </figcaption>
    <img src={svg} alt={en ? 'Network structure, robustness and comparison results' : '网络结构、鲁棒性与对照实验结果'} />
  </figure>
}

type CompletedExperiment = NetworkExperiment & { archive?: Blob }

// Allocate URLs only for mounted results, and release them on replacement,
// input changes, or navigation away from this project.
function useDownloadLinks(result?: CompletedExperiment) {
  const [links, setLinks] = useState<{ result: CompletedExperiment; urls: DownloadLinks }>()
  useEffect(() => {
    if (!result) {
      setLinks(undefined)
      return
    }
    const urls = {
      svg: URL.createObjectURL(new Blob([result.svg], { type: 'image/svg+xml' })),
      csv: URL.createObjectURL(new Blob([result.csv], { type: 'text/csv;charset=utf-8' })),
      markdown: URL.createObjectURL(new Blob([result.markdown], { type: 'text/markdown;charset=utf-8' })),
      zip: result.archive && URL.createObjectURL(result.archive),
    }
    setLinks({ result, urls })
    return () => Object.values(urls).forEach((url) => { if (url) URL.revokeObjectURL(url) })
  }, [result])
  return links?.result === result ? links?.urls : undefined
}

export function LocalExperiment({ projectId, input, disabled }: {
  projectId: string
  input: ExperimentInput
  disabled: boolean
}) {
  const en = useLocale() === 'en'
  const active = useRef<AbortController | null>(null)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [completed, setCompleted] = useState<CompletedExperiment>()
  const links = useDownloadLinks(completed)
  useEffect(() => () => active.current?.abort(), [])

  async function run() {
    if (disabled || active.current) return
    const controller = new AbortController()
    active.current = controller
    setRunning(true)
    setError('')
    try {
      const response = await runNetworkExperiment(projectId, input.file.versionId, input.directed, input.options, controller.signal)
      if (controller.signal.aborted) return
      if (!matchesNetworkInput(input, response)) {
        setCompleted(undefined)
        setError(en ? 'The results do not match the selected edge list or settings. Refresh the preview and retry.'
          : '实验结果与本次边表版本或参数不符，请刷新预览后重试。')
        return
      }
      let archive: Blob | undefined
      try {
        archive = new Blob([await networkBundle(input, response)], { type: 'application/zip' })
      } catch {
        // A packaging failure must not discard a successful local calculation.
        if (controller.signal.aborted) return
        setError(en ? 'Could not create the ZIP. Download the individual files below.'
          : 'ZIP 打包失败，请分别下载下方的结果文件。')
      }
      if (!controller.signal.aborted) setCompleted({ ...response, archive })
    } catch (cause) {
      if (!controller.signal.aborted) setError(errorMessage(cause))
    } finally {
      active.current = null
      setRunning(false)
    }
  }

  return <>
    <div className="workflow-actions">
      <button type="button" className="button outline" disabled={disabled || running} onClick={() => void run()}>
        {running ? (en ? 'Running locally…' : '本机实验运行中…') : (en ? 'Run local experiment' : '运行本机实验')}
      </button>
      {running && <button type="button" className="button outline" onClick={() => active.current?.abort()}>
        {en ? 'Cancel experiment' : '取消实验'}
      </button>}
    </div>
    <p className="workflow-note">{en
      ? 'This local experiment runs independently of the workflow and needs no model. Download the results before changing inputs or leaving this page.'
      : '本机实验可独立运行，无需模型，不改变工作流。更改输入或离开页面前请下载结果。'}</p>
    {error && <p role="alert" className="form-error">{error}</p>}
    {links && <>
      {links.zip && <p role="status" className="workflow-note">{en
        ? 'The ZIP includes the report, figure, data and a manifest with the settings, input version and SHA-256. The report lists the project file path. Raw edges are excluded.'
        : '实验 ZIP 含报告、图、数据和记录参数、输入版本与 SHA-256 的清单。报告保留项目内文件路径，包内不含原始边表。'}</p>}
      <NetworkResults {...links} archiveName={'network-' + input.file.sha256.slice(0, 12) + '.zip'} />
    </>}
  </>
}
