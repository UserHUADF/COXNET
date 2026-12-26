import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { useLocale } from './i18n'
import { errorMessage, ProjectApiError } from './projects'
import { listTasks } from './tasks'
import type { Task } from './tasks'
import { getNetworkProfile, runNetworkExperiment } from './workflow'
import type { NetworkExperiment, NetworkOptions, NetworkProfile } from './workflow'
import { listFiles, saveText } from './workspace'
import type { FileRecord } from './workspace'

const edgeExtension = /\.(csv|tsv|txt|edgelist)$/i
const maxBytes = 5 * 1024 * 1024
const receiptLimit = 8

export interface NetworkDraft {
  file?: FileRecord
  directed: boolean
  receipts: Task[]
  weightColumn?: string
  timeColumn?: string
  timeBins?: string
  edgeBudget?: string
}

function useChoices<T>(projectId: string, fetchPage: (id: string, signal: AbortSignal, cursor?: string) =>
  Promise<{ items: T[]; nextCursor?: string }>) {
  const [page, setPage] = useState<{ items: T[]; nextCursor?: string }>({ items: [] })
  const [query, setQuery] = useState<{ cursor?: string }>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(15_000)])
    void fetchPage(projectId, signal, query.cursor).then((next) => {
      if (!controller.signal.aborted) setPage((previous) => query.cursor
        ? { ...next, items: [...previous.items, ...next.items] } : next)
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(errorMessage(cause))
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
    return () => controller.abort()
  }, [projectId, fetchPage, query])
  function load(cursor?: string) {
    setLoading(true)
    setError('')
    setQuery({ cursor })
  }
  return { ...page, loading, error, load }
}

function validateNetworkDraft(draft: NetworkDraft, en: boolean) {
  const { weightColumn = '', timeColumn = '', timeBins = '', edgeBudget = '' } = draft
  const validColumn = (value: string) => !value || value === '0' || (/^\d+$/.test(value) && +value >= 3 && +value <= 64)
  if (!validColumn(weightColumn) || !validColumn(timeColumn)) {
    return en ? 'Use column numbers 3–64, or 0 to disable.' : '列号须为 3 至 64 的整数，填 0 可关闭。'
  }
  if (+timeColumn && +timeColumn === +weightColumn) {
    return en ? 'Weight and time must use different columns.' : '权重和时间不能使用同一列。'
  }
  if (+timeColumn && timeBins && (!/^\d+$/.test(timeBins) || +timeBins < 2 || +timeBins > 24)) {
    return en ? 'Choose 2–24 time bins.' : '时间窗数须为 2 至 24 的整数。'
  }
  if (edgeBudget && (!/^\d+$/.test(edgeBudget) || +edgeBudget < 1 || !Number.isSafeInteger(+edgeBudget))) {
    return en ? 'Enter a positive integer for the edge budget or leave it blank.' : '删边预算须为正整数，也可留空。'
  }
}

export function useNetworkPreview(projectId: string, draft: NetworkDraft) {
  const en = useLocale() === 'en'
  const { file, directed, weightColumn = '', timeColumn = '', timeBins = '', edgeBudget = '' } = draft
  const invalid = validateNetworkDraft(draft, en)
  const [retry, setRetry] = useState(0)
  const query = useMemo(() => {
    if (!file || invalid) return undefined
    const options: NetworkOptions | undefined = +weightColumn || +timeColumn || edgeBudget ? {
      weightColumn: +weightColumn || undefined, timeColumn: +timeColumn || undefined,
      timeBins: +timeColumn ? +timeBins || 6 : undefined, edgeBudget: +edgeBudget || undefined,
    } : undefined
    return { projectId, file, directed, options }
  }, [projectId, file, directed, weightColumn, timeColumn, timeBins, edgeBudget, invalid, retry])
  const [result, setResult] = useState<{ query: typeof query; profile?: NetworkProfile; error?: string }>()
  useEffect(() => {
    if (!query) return
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(15_000)])
    const timer = window.setTimeout(() => {
      void getNetworkProfile(query.projectId, query.file.versionId, query.file.sha256, query.directed, query.options, signal)
        .then((profile) => {
          if (!controller.signal.aborted) setResult({ query, profile })
        }).catch((cause: unknown) => {
          if (!controller.signal.aborted) setResult({ query, error: errorMessage(cause) })
        })
    }, 180)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [query])
  const current = result?.query === query ? result : undefined
  const profile = current?.profile
  const options = query?.options
  const overBudget = profile && options?.edgeBudget && options.edgeBudget > profile.edges
  const error = invalid || current?.error || (overBudget
    ? (en ? `Remove at most ${profile.edges} edges.` : `删边预算不能超过有效边数 ${profile.edges}。`) : '')
  return { options, profile, error, retry: current?.error ? () => setRetry((value) => value + 1) : undefined }
}

type Preview = ReturnType<typeof useNetworkPreview>

function NetworkPreview({ preview, directed }: { preview: Preview; directed: boolean }) {
  const en = useLocale() === 'en'
  const { profile, error, options, retry } = preview
  if (error) return <div className="workflow-actions">
    <p className="form-error" role="alert">{error}</p>
    {retry && <button className="button outline" type="button" onClick={retry}>{en ? 'Retry preview' : '重新预览'}</button>}
  </div>
  if (!profile) return <p className="workflow-note" role="status">{en ? 'Checking inputs locally before launch…' : '正在本机核对边表和实验设置，核对完成后可启动。'}</p>
  const { nodes, edges, largest, rows, header, invalid, loops, duplicates, extra } = profile
  const budget = options?.edgeBudget ?? Math.max(1, Math.floor(edges / 10))
  return <div className="workflow-artifact-page" role="status">
    <strong>{en ? 'Local preview' : '本机预览'} · {en ? `${nodes} nodes · ${edges} edges` : `${nodes} 个节点 · ${edges} 条有效边`}</strong>
    <p className="workflow-note">{en
      ? `${rows} data rows · ${header ? 'Header detected' : 'No header detected'} · Largest ${directed ? 'weakly connected ' : ''}component: ${largest} nodes.`
      : `${rows} 行数据，${header ? '已识别表头' : '未识别表头'}。最大${directed ? '弱' : ''}连通分量含 ${largest} 个节点。`}</p>
    <p className="workflow-note">{en
      ? `Missing endpoints ${invalid} · Self-loops ${loops} · Duplicates ${duplicates} · Rows with extra columns ${extra}`
      : `缺端点 ${invalid} 行 · 自环 ${loops} 条 · 重边 ${duplicates} 条 · 含额外列 ${extra} 行`}</p>
    {options?.weightColumn && <p className="workflow-note">{en
      ? `Total weight ${profile.totalWeight} · Maximum node strength ${profile.maxStrength}`
      : `总权重 ${profile.totalWeight} · 最大节点强度 ${profile.maxStrength}`}</p>}
    {!!profile.snapshots?.length && <details className="workflow-artifact-history">
      <summary>{en ? `${profile.events} events across ${profile.snapshots.length} time bins`
        : `${profile.events} 次事件 · ${profile.snapshots.length} 个时间窗`}</summary>
      <div className="network-snapshots" tabIndex={0}>
        <table>
          <thead><tr>{(en ? ['Start', 'End', 'Events', 'Nodes', 'Edges', 'Largest component', 'Retained edges', 'Weight']
            : ['起始', '结束', '事件数', '节点数', '边数', '最大连通分量', '与前窗共有边', '总权重'])
            .map((label) => <th key={label} scope="col">{label}</th>)}</tr></thead>
          <tbody>{profile.snapshots.map((bin, i) => <tr key={bin.index}>
            <td>{bin.start}</td><td>{bin.end}</td><td>{bin.events}</td><td>{bin.nodes}</td><td>{bin.edges}</td>
            <td>{bin.largest}</td><td>{i ? bin.retained : '—'}</td><td>{bin.weight}</td>
          </tr>)}</tbody>
        </table>
      </div>
    </details>}
    <p className="workflow-note"><strong>{profile.baselineEligible
      ? (en ? `Edge removal budget: ${budget} of ${edges}` : `删边预算 ${budget} / ${edges} 条`)
      : (en ? 'Above 20,000 nodes or 100,000 edges, only the profile is available. Removal experiments and the null model are skipped.'
        : '超过 2 万个节点或 10 万条有效边时，仅输出数据体检结果，跳过移除实验和零模型检验。')}</strong></p>
  </div>
}

export function NetworkResults({ svg, csv, markdown }: { svg: string; csv: string; markdown?: string }) {
  const en = useLocale() === 'en'
  return <figure className="network-results">
    <img src={svg} alt={en ? 'Network structure, robustness and comparison results' : '网络结构、鲁棒性与对照实验结果'} />
    <figcaption className="workflow-actions">
      <a className="workflow-download" href={svg} download="network.svg">{en ? 'Download SVG' : '下载 SVG 图'}</a>
      <a className="workflow-download" href={csv} download="network.csv">{en ? 'Download CSV' : '下载 CSV 数据'}</a>
      {markdown && <a className="workflow-download" href={markdown} download="network.md">{en ? 'Download Markdown report' : '下载 Markdown 报告'}</a>}
    </figcaption>
  </figure>
}

function LocalExperiment({ projectId, versionId, directed, options, disabled }: {
  projectId: string
  versionId: string
  directed: boolean
  options?: NetworkOptions
  disabled: boolean
}) {
  const en = useLocale() === 'en'
  const active = useRef<AbortController | null>(null)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [links, setLinks] = useState<NetworkExperiment>()
  useEffect(() => () => active.current?.abort(), [])
  useEffect(() => () => {
    if (links) Object.values(links).forEach((url) => URL.revokeObjectURL(url))
  }, [links])

  async function run() {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setRunning(true)
    setError('')
    try {
      const result = await runNetworkExperiment(projectId, versionId, directed, options, controller.signal)
      if (controller.signal.aborted) return
      setLinks({
        svg: URL.createObjectURL(new Blob([result.svg], { type: 'image/svg+xml' })),
        csv: URL.createObjectURL(new Blob([result.csv], { type: 'text/csv;charset=utf-8' })),
        markdown: URL.createObjectURL(new Blob([result.markdown], { type: 'text/markdown;charset=utf-8' })),
      })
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
      ? 'Runs locally without a model. Download results before changing inputs. This does not modify the workflow, which runs its own baseline after protocol confirmation.'
      : '仅在本机计算，无需配置模型，不改变已有工作流。更改输入前请下载结果。工作流在方案确认后会独立运行并保存基线。'}</p>
    {error && <p role="alert" className="form-error">{error}</p>}
    {links && <NetworkResults {...links} />}
  </>
}

export function WorkflowNetworkOptions({ projectId, draft, preview, disabled, uploading, onUploading, onSaved, onChange }: {
  projectId: string
  draft: NetworkDraft
  preview: Preview
  disabled: boolean
  uploading: boolean
  onUploading: (busy: boolean) => void
  onSaved: (path: string) => void
  onChange: (draft: NetworkDraft) => void
}) {
  const en = useLocale() === 'en'
  const id = useId()
  const input = useRef<HTMLInputElement>(null)
  const upload = useRef<AbortController | null>(null)
  const [uploadError, setUploadError] = useState('')
  const files = useChoices(projectId, listFiles)
  const tasks = useChoices(projectId, listTasks)
  const locked = disabled || uploading
  // Keep explicitly selected versions available even when a refresh brings in newer data.
  const versions = new Map(files.items.filter((file) => edgeExtension.test(file.path) && file.size > 0 && file.size <= maxBytes)
    .map((file) => [file.versionId, file]))
  if (draft.file) versions.set(draft.file.versionId, draft.file)
  const receipts = new Map(tasks.items.filter((task) => task.kind === 'experiment-comparison' && task.status === 'SUCCEEDED')
    .map((task) => [task.taskId, task]))
  for (const selected of draft.receipts) receipts.set(selected.taskId, selected)

  useEffect(() => () => {
    if (upload.current) {
      upload.current.abort()
      onUploading(false)
    }
  }, [onUploading])

  async function importEdges(file: File) {
    if (locked || upload.current) return
    setUploadError('')
    if (!edgeExtension.test(file.name) || file.size === 0 || file.size > maxBytes) {
      setUploadError(en ? 'Choose a non-empty CSV, TSV, TXT or .edgelist up to 5 MiB.' : '请选择非空的 CSV、TSV、TXT 或 .edgelist 文件，最大 5 MiB。')
      return
    }
    const controller = new AbortController()
    upload.current = controller
    onUploading(true)
    try {
      const bytes = await file.arrayBuffer()
      if (controller.signal.aborted) return
      const content = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes)
      const path = `data/${file.name}`
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30_000)])
      const saved = await saveText(projectId, path, content, '', signal)
      if (controller.signal.aborted) return
      if (saved.path !== path || saved.content !== content) {
        throw new ProjectApiError(en ? 'The saved file differs from the upload.' : '上传内容与保存的版本不一致，请核对文件。', 502)
      }
      const { versionId, sha256, size, createdAt } = saved
      onChange({ directed: false, receipts: draft.receipts, file: { path, versionId, sha256, size, createdAt } })
      onSaved(path)
      files.load()
    } catch (cause) {
      if (controller.signal.aborted) return
      if (cause instanceof ProjectApiError && cause.status === 409) {
        setUploadError(en ? 'This path already exists. Rename the file or select its saved version.' : '工作区已有同名文件。请改名上传，或选择已保存的版本。')
      } else {
        setUploadError(cause instanceof TypeError ? (en ? 'Save the edge list as UTF-8 and retry.' : '请将边表另存为 UTF-8 后重试。') : errorMessage(cause))
      }
    } finally {
      upload.current = null
      if (!controller.signal.aborted) onUploading(false)
    }
  }

  return <>
    <div className="field network-inputs">
      <label htmlFor={`${id}-edges`}>{en ? 'Workspace edge list (optional)' : '工作区边表（可选）'}</label>
      <select id={`${id}-edges`} disabled={locked} value={draft.file?.versionId ?? ''}
        onChange={(event) => {
          setUploadError('')
          const file = versions.get(event.currentTarget.value)
          onChange({ file, directed: false, receipts: draft.receipts })
        }}>
        <option value="">{en ? 'No edge list · leave data pending' : '暂不使用边表 · 数据待补'}</option>
        {[...versions.values()].map((file) => <option key={file.versionId} value={file.versionId}>
          {file.path} · {file.sha256.slice(0, 12)}
        </option>)}
      </select>
      <div className="workflow-actions">
        <input ref={input} type="file" hidden accept=".csv,.tsv,.txt,.edgelist" onChange={(event) => {
          const file = event.currentTarget.files?.[0]
          event.currentTarget.value = ''
          if (file) void importEdges(file)
        }} />
        <button type="button" className="button outline" disabled={locked} onClick={() => input.current?.click()}>
          {uploading ? (en ? 'Uploading…' : '正在上传…') : (en ? 'Upload edge list' : '上传边表')}
        </button>
        <button type="button" className="button outline" disabled={locked || files.loading}
          onClick={() => files.load()}>{en ? 'Refresh files' : '刷新文件'}</button>
        {files.nextCursor && <button type="button" className="button outline" disabled={locked || files.loading}
          onClick={() => files.load(files.nextCursor)}>{en ? 'More files' : '更多文件'}</button>}
      </div>
      {uploadError && <p role="alert" className="form-error">{uploadError}</p>}
      {files.error && <p role="alert" className="form-error">{files.error}</p>}
      <p className="workflow-note">{en
        ? 'UTF-8 CSV, TSV, TXT or .edgelist up to 5 MiB, 300,000 rows and 200,000 nodes. The first two columns define the endpoints.'
        : '支持 UTF-8 编码的 CSV、TSV、TXT、.edgelist，限 5 MiB、30 万行、20 万节点。前两列为边的起点和终点。'}</p>
      {draft.file && <>
        <label htmlFor={`${id}-direction`}>{en ? 'Edge direction' : '边的方向'}</label>
        <select id={`${id}-direction`} value={draft.directed ? 'directed' : 'undirected'} disabled={locked}
          onChange={(event) => onChange({ ...draft, directed: event.currentTarget.value === 'directed' })}>
          <option value="undirected">{en ? 'Undirected' : '无向网络'}</option>
          <option value="directed">{en ? 'Directed · column 1 → column 2' : '有向网络 · 第一列 → 第二列'}</option>
        </select>
        <div className="network-options">
          <label className="field">
            <span>{en ? 'Weight column' : '权重列号'}</span>
            <input inputMode="numeric" value={draft.weightColumn ?? ''} disabled={locked} placeholder={en ? 'Off' : '留空关闭'}
              onChange={(event) => onChange({ ...draft, weightColumn: event.currentTarget.value })} />
          </label>
          <label className="field">
            <span>{en ? 'Time column' : '时间列号'}</span>
            <input inputMode="numeric" value={draft.timeColumn ?? ''} disabled={locked} placeholder={en ? 'Off' : '留空关闭'}
              onChange={(event) => onChange({ ...draft, timeColumn: event.currentTarget.value })} />
          </label>
          <label className="field">
            <span>{en ? 'Time bins' : '等宽时间窗数'}</span>
            <input inputMode="numeric" value={draft.timeBins ?? '6'} disabled={locked || !Number(draft.timeColumn)} placeholder="6"
              onChange={(event) => onChange({ ...draft, timeBins: event.currentTarget.value })} />
          </label>
          <label className="field">
            <span>{en ? 'Edge removal budget' : '删边预算'}</span>
            <input inputMode="numeric" value={draft.edgeBudget ?? ''} disabled={locked} placeholder={en ? 'Auto' : '自动'}
              onChange={(event) => onChange({ ...draft, edgeBudget: event.currentTarget.value })} />
          </label>
        </div>
        <p className="workflow-note">{en
          ? 'Columns are numbered from 1. Choose distinct columns 3–64 or leave blank to disable. Positive finite weights are summed across duplicate edges. Use numeric times or ISO dates to group events into 2–24 equal-width bins.'
          : '列号从 1 开始。权重和时间可分别指定第 3 至 64 列，不能同列，留空关闭。权重须为正有限数，重边权重求和。时间可用数值或 ISO 日期，按事件划分 2 至 24 个等宽时间窗。'}</p>
        <p className="workflow-note">{en
          ? 'Remove 1–E edges from the static aggregate. The default is 10% of valid edges, rounded down with a minimum of one. Compare against 100 random trials at the same budget. The null model preserves degrees on the undirected projection.'
          : '在静态聚合网络上删除 1 至 E 条边，默认取有效边数的 10% 向下取整，至少 1 条。以 100 次同预算随机删边作对照。零模型保持无向投影的节点度。'}</p>
        <NetworkPreview preview={preview} directed={draft.directed} />
        {preview.profile && !preview.error && <LocalExperiment projectId={projectId}
          versionId={draft.file.versionId} directed={draft.directed} options={preview.options} disabled={locked} />}
      </>}
    </div>
    <details className="workflow-artifact-history">
      <summary>{en ? 'Paired experiment receipts (optional)' : '配对实验回执（可选）'} · {draft.receipts.length}/{receiptLimit}</summary>
      <div className="workflow-run-history-content">
        <p className="workflow-note">{en ? 'Run paired comparisons in Lab & Survey, then refresh this list.' : '可先在「实验与市调」完成配对比较，再刷新列表。'}</p>
        {[...receipts.values()].map((task) => {
          const checked = draft.receipts.some((item) => item.taskId === task.taskId)
          return <label className="workflow-checkpoint" key={task.taskId}>
            <input type="checkbox" checked={checked} disabled={locked || (!checked && draft.receipts.length >= receiptLimit)}
              onChange={() => onChange({ ...draft, receipts: checked
                ? draft.receipts.filter((item) => item.taskId !== task.taskId) : [...draft.receipts, task] })} />
            <span><bdi>{task.inputs?.[0]?.path}</bdi> · {task.instruction} · {task.taskId.slice(0, 8)}</span>
          </label>
        })}
        {tasks.error && <p role="alert" className="form-error">{tasks.error}</p>}
        {!tasks.loading && !tasks.error && !receipts.size && <p className="workflow-note">
          {en ? 'No completed comparisons on these pages.' : '已加载的任务中暂无已完成的配对比较。'}
        </p>}
        <div className="workflow-actions">
          <button type="button" className="button outline" disabled={locked || tasks.loading}
            onClick={() => tasks.load()}>{en ? 'Refresh receipts' : '刷新回执'}</button>
          {tasks.nextCursor && <button type="button" className="button outline" disabled={locked || tasks.loading}
            onClick={() => tasks.load(tasks.nextCursor)}>{en ? 'More tasks' : '更多任务'}</button>}
        </div>
      </div>
    </details>
  </>
}
