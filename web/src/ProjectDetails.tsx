import { useCallback, useEffect, useRef, useState } from 'react'
import type { MouseEvent } from 'react'
import {
  ChatIcon, CloseIcon, DiagramIcon, LabIcon, ManuscriptIcon, MaterialsIcon,
  OverviewIcon, SettingsIcon, SparkleIcon, WorkflowIcon,
} from './Icons'
import { t, templateLabel, useLocale } from './i18n'
import { lazyPanel } from './LazyPanel'
import { TaskPanel } from './LazyTaskPanel'
import { LoadingState, ProjectDate, RequestError } from './ProjectUI'
import { usePanelFocus } from './usePanelFocus'
import type { CreateProjectLaunchOptions } from './CreateProjectForm'
import type { ReviewLink } from './notificationApi'
import type { Task, TaskLink } from './tasks'
import type { WorkflowRunLink } from './WorkflowRunHistory'
import { bundleAddState } from './WorkspaceBundle'
import type { BundleEntry, BundleSelection } from './WorkspaceBundle'
import type { Material } from './materials'
import { errorMessage, getProject, ProjectApiError } from './projects'
import type { Project } from './projects'
import {
  isManuscriptSelection, isManuscriptSelections, isTurnReferences, manuscriptSelectionLimit, sameManuscriptSelection, turnReferenceLimit,
} from './turns'
import type { ManuscriptSelection, ManuscriptSelectionInput, TurnReference } from './turns'
import { workspaceBundleItemKey } from './workspace'
import type { FileRecord } from './workspace'

const Conversation = lazyPanel('panel.conversation', async () => (await import('./Conversation')).Conversation)
const DiagramPanel = lazyPanel('panel.diagramWorkspace', async () => (await import('./DiagramPanel')).DiagramPanel)
const EngineeringPreview = lazyPanel('tab.diagrams', async () => (await import('./EngineeringPreview')).EngineeringPreview)
const LiteraturePanel = lazyPanel('panel.literature', async () => (await import('./LiteraturePanel')).LiteraturePanel)
const MaterialPanel = lazyPanel('panel.materials', async () => (await import('./MaterialPanel')).MaterialPanel)
const ProjectAdministration = lazyPanel('panel.administration', async () => (await import('./ProjectAdministration')).ProjectAdministration)
const ProjectArtifacts = lazyPanel('panel.artifacts', async () => (await import('./ProjectArtifacts')).ProjectArtifacts)
const ProjectEventsPanel = lazyPanel('tab.overview', async () => (await import('./ProjectEventsPanel')).ProjectEventsPanel)
const ProjectMemorySummary = lazyPanel('panel.memorySummary', async () => (await import('./ProjectMemorySummary')).ProjectMemorySummary)
const ProjectTaskQueue = lazyPanel('panel.backgroundTasks', async () => (await import('./ProjectTaskQueue')).ProjectTaskQueue)
const QuestionnairePanel = lazyPanel('tab.compute', async () => (await import('./QuestionnairePanel')).QuestionnairePanel)
const RestrictedScriptPanel = lazyPanel('panel.restrictedScripts', async () => (await import('./RestrictedScriptPanel')).RestrictedScriptPanel)
const ReviewNoticeDetail = lazyPanel('notifications.openReview', async () => (await import('./ReviewNoticeDetail')).ReviewNoticeDetail)
const SurveyPanel = lazyPanel('panel.survey', async () => (await import('./SurveyPanel')).SurveyPanel)
const WorkflowPanel = lazyPanel('tab.workflow', async () => (await import('./WorkflowPanel')).WorkflowPanel)
const ManuscriptPanel = lazyPanel('panel.textWorkspace', async () => (await import('./ManuscriptPanel')).ManuscriptPanel)

export type ProjectDomainTab =
  | 'overview'
  | 'workflow'
  | 'manuscript'
  | 'materials'
  | 'compute'
  | 'diagrams'
  | 'conversation'
  | 'settings'

type DetailState = { kind: 'loading' } | { kind: 'ready'; project: Project } | { kind: 'error'; message: string }

function readReferences(key: string): TurnReference[] {
  try {
    const saved: unknown = JSON.parse(sessionStorage.getItem(key) ?? 'null')
    return isTurnReferences(saved) ? saved : []
  } catch {
    return []
  }
}

function readManuscriptSelections(key: string): ManuscriptSelection[] {
  try {
    const saved: unknown = JSON.parse(sessionStorage.getItem(key) ?? 'null')
    if (isManuscriptSelections(saved)) return saved
    return isManuscriptSelection(saved) ? [saved] : []
  } catch {
    return []
  }
}

const validDomainTabs = new Set<ProjectDomainTab>([
  'overview', 'workflow', 'manuscript', 'materials', 'compute', 'diagrams', 'conversation', 'settings',
])

const fragmentTabs: Record<string, ProjectDomainTab> = {
  'project-workspace': 'manuscript',
  'workspace-bundle': 'manuscript',
  'project-workflow': 'workflow',
  'project-diagrams': 'diagrams',
  'conversation-title': 'conversation',
}

function fragmentId(hash: string) {
  try {
    return decodeURIComponent(hash.replace(/^#/, ''))
  } catch {
    return ''
  }
}

function tabFromHash(hash: string): ProjectDomainTab | undefined {
  const id = fragmentId(hash)
  if (id.startsWith('conversation-turn-')) return 'conversation'
  return Object.hasOwn(fragmentTabs, id) ? fragmentTabs[id] : undefined
}

function tabFromLocation(): ProjectDomainTab | undefined {
  if (typeof window === 'undefined') return undefined
  const hashTab = tabFromHash(window.location.hash)
  if (hashTab) return hashTab
  const param = new URLSearchParams(window.location.search).get('tab')
  if (param && validDomainTabs.has(param as ProjectDomainTab)) return param as ProjectDomainTab
  return undefined
}

function initialDomainTab(
  launch?: CreateProjectLaunchOptions,
  taskLink?: TaskLink,
  workflowRunLink?: WorkflowRunLink,
  reviewLink?: ReviewLink,
): ProjectDomainTab {
  if (workflowRunLink || launch?.startMode === 'start_workflow') return 'workflow'
  if (taskLink) return 'compute'
  if (reviewLink) return 'overview'
  if (launch?.startMode === 'collaborate') return 'conversation'
  return tabFromLocation() ?? 'overview'
}

export function ProjectDetails({
  projectId, modelRevision, launch, taskLink, workflowRunLink, reviewLink,
  onClearTarget,
  copilotOpen = false, onToggleCopilot, requestedTab,
  onUpdated, onDeleted,
}: {
  projectId: string
  modelRevision: number
  launch?: CreateProjectLaunchOptions
  taskLink?: TaskLink
  workflowRunLink?: WorkflowRunLink
  reviewLink?: ReviewLink
  onClearTarget?: (replaceUrl?: boolean) => void
  copilotOpen?: boolean
  onToggleCopilot?: () => void
  requestedTab?: { tab: ProjectDomainTab; seq: number }
  onUpdated: (project: Project) => void
  onDeleted?: (projectId: string) => void
}) {
  const locale = useLocale()
  const workspace = useRef<HTMLDivElement>(null)
  const [fragment, setFragment] = useState(() => ({
    hash: typeof window === 'undefined' ? '' : window.location.hash,
  }))
  const [detail, setDetail] = useState<DetailState>({ kind: 'loading' })
  const [retry, setRetry] = useState(0)
  const [activeTab, setActiveTab] = useState<ProjectDomainTab>(() =>
    initialDomainTab(launch, taskLink, workflowRunLink, reviewLink),
  )
  const [visitedTabs, setVisitedTabs] = useState<ReadonlySet<ProjectDomainTab>>(() =>
    new Set([initialDomainTab(launch, taskLink, workflowRunLink, reviewLink)]),
  )
  const referenceKey = `research.references.${projectId}`
  const manuscriptKey = `research.manuscript-selection.${projectId}`
  const [references, setReferences] = useState(() => readReferences(referenceKey))
  const [manuscriptSelections, setManuscriptSelections] = useState(() => readManuscriptSelections(manuscriptKey))
  const [publishedPaths, setPublishedPaths] = useState<string[]>([])
  const [bundleItems, setBundleItems] = useState<BundleEntry[]>([])
  const [workflowRefresh, setWorkflowRefresh] = useState(0)
  const [acceptanceDraft, setAcceptanceDraft] = useState<{ file: FileRecord; openId: number }>()
  const [taskUpdates, setTaskUpdates] = useState<Task[]>([])

  const selectTab = useCallback((nextTab: ProjectDomainTab, options?: { pushHistory?: boolean; hash?: string }) => {
    setActiveTab(nextTab)
    onClearTarget?.(false)
    if (options?.pushHistory !== false && typeof window !== 'undefined') {
      const url = new URL(window.location.href)
      const beforeHref = url.href
      const nextHash = options?.hash ? (options.hash.startsWith('#') ? options.hash : `#${options.hash}`) : ''
      url.searchParams.delete('workflowRun')
      url.searchParams.delete('task')
      url.searchParams.delete('review')
      url.searchParams.delete('reviewVersion')
      url.searchParams.delete('reviewKind')
      if (nextTab === 'overview') url.searchParams.delete('tab')
      else url.searchParams.set('tab', nextTab)
      url.hash = nextHash
      if (url.href !== beforeHref) window.history.pushState(null, '', url.href)
    }
    setFragment({ hash: options?.hash ?? '' })
  }, [onClearTarget])

  useEffect(() => {
    if (typeof window === 'undefined') return
    const url = new URL(window.location.href)
    const rawTab = url.searchParams.get('tab')
    if (rawTab !== null && !validDomainTabs.has(rawTab as ProjectDomainTab)) {
      url.searchParams.delete('tab')
      window.history.replaceState(null, '', url.href)
    }
  }, [])

  useEffect(() => {
    if (workflowRunLink) setActiveTab('workflow')
    else if (taskLink) setActiveTab('compute')
    else if (reviewLink) setActiveTab('overview')
  }, [workflowRunLink, taskLink, reviewLink])

  useEffect(() => {
    if (!requestedTab) return
    const hash = Object.keys(fragmentTabs).find((id) => fragmentTabs[id] === requestedTab.tab)
    selectTab(requestedTab.tab, { hash })
  }, [requestedTab, selectTab])

  useEffect(() => {
    function syncTabFromUrl() {
      const urlTab = tabFromLocation()
      if (urlTab) setActiveTab(urlTab)
      else setActiveTab('overview')
      setFragment({ hash: window.location.hash })
    }
    window.addEventListener('popstate', syncTabFromUrl)
    window.addEventListener('hashchange', syncTabFromUrl)
    return () => {
      window.removeEventListener('popstate', syncTabFromUrl)
      window.removeEventListener('hashchange', syncTabFromUrl)
    }
  }, [])

  const handleFragmentNavigation = useCallback((event: MouseEvent<HTMLDivElement>) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    const target = event.target
    if (!(target instanceof Element)) return
    const anchor = target.closest<HTMLAnchorElement>('a[href^="#"]')
    if (!anchor) return
    const hash = anchor.getAttribute('href') ?? ''
    const mappedTab = tabFromHash(hash)
    if (!mappedTab) return
    event.preventDefault()
    if (mappedTab === 'conversation' && copilotOpen) {
      setFragment({ hash })
      return
    }
    selectTab(mappedTab, { pushHistory: true, hash })
  }, [copilotOpen, selectTab])

  const refreshWorkflow = useCallback(() => setWorkflowRefresh((version) => version + 1), [])

  const onTaskChanged = useCallback((task: Task) => {
    setTaskUpdates((previous) => {
      const newer = previous.find((item) => item.taskId === task.taskId && item.revision >= task.revision)
      return newer ? previous : [...previous.filter((item) => item.taskId !== task.taskId), task]
    })
  }, [])

  const templateId = detail.kind === 'ready' ? detail.project.templateId : undefined
  const hasWorkflow = templateId !== undefined && templateId !== 'freeform'
    && templateId !== 'automatic_review' && templateId !== 'interactive_survey' && templateId !== 'engineering_project'

  function reviewAppliedFile(file: FileRecord) {
    setAcceptanceDraft((current) => ({ file, openId: (current?.openId ?? 0) + 1 }))
    refreshWorkflow()
    if (hasWorkflow) selectTab('workflow', { pushHistory: true, hash: '#project-workflow' })
  }

  function addWorkspacePath(path: string) {
    setPublishedPaths((paths) => paths.includes(path) ? paths : [path, ...paths])
  }

  const taskSync = { modelRevision, updates: taskUpdates, onTaskChanged, onReviewAppliedFile: hasWorkflow ? reviewAppliedFile : undefined }
  const bundleSelection: BundleSelection = {
    items: bundleItems,
    onAdd: (item) => setBundleItems((current) => bundleAddState(current, item) === 'available' ? [...current, item] : current),
    onRemove: (item) => {
      const key = workspaceBundleItemKey(item)
      setBundleItems((current) => current.filter((entry) => workspaceBundleItemKey(entry) !== key))
    },
  }

  useEffect(() => {
    try {
      if (references.length) sessionStorage.setItem(referenceKey, JSON.stringify(references))
      else sessionStorage.removeItem(referenceKey)
    } catch {
      // The selected references remain available when session storage is restricted.
    }
  }, [referenceKey, references])

  useEffect(() => {
    try {
      if (manuscriptSelections.length) {
        const saved = manuscriptSelections.length === 1 ? manuscriptSelections[0] : manuscriptSelections
        sessionStorage.setItem(manuscriptKey, JSON.stringify(saved))
      } else sessionStorage.removeItem(manuscriptKey)
    } catch {
      // The current selection remains available when session storage is restricted.
    }
  }, [manuscriptKey, manuscriptSelections])

  function addManuscriptSelection(selection: ManuscriptSelection) {
    setManuscriptSelections((current) => {
      if (current.some(({ path }) => path === selection.path)) {
        return current.map((item) => item.path === selection.path ? selection : item)
      }
      return current.length < manuscriptSelectionLimit ? [...current, selection] : current
    })
  }

  const clearManuscriptSelections = useCallback((sent: readonly ManuscriptSelectionInput[]) => {
    setManuscriptSelections((current) => current.filter((item) =>
      !sent.some((selection) => sameManuscriptSelection(item, selection))))
  }, [])

  const clearReferences = useCallback((matches: (reference: TurnReference) => boolean) => {
    setReferences((current) => current.filter((reference) => !matches(reference)))
  }, [])

  function addReferenceQuote(selection: TurnReference) {
    setReferences((current) => {
      if (current.some((reference) => reference.materialId === selection.materialId)) {
        return current.map((reference) => reference.materialId === selection.materialId ? selection : reference)
      }
      return current.length < turnReferenceLimit ? [...current, selection] : current
    })
  }

  function addPdfQuote({ materialId, name, sha256 }: Material, page: number, quote: string, renderedPdfSha256?: string) {
    addReferenceQuote({ materialId, name, sha256, page, quote, ...(renderedPdfSha256 ? { renderedPdfSha256 } : {}) })
  }

  function addWordQuote({ materialId, name, sha256 }: Material, wordQuote: string) {
    addReferenceQuote({ materialId, name, sha256, wordQuote })
  }

  function toggleReference({ materialId, name, sha256 }: Material) {
    const fullReference = { materialId, name, sha256 }
    setReferences((current) => {
      const existing = current.find((reference) => reference.materialId === materialId)
      if (existing?.wordQuote !== undefined) {
        return current.map((reference) => reference === existing ? fullReference : reference)
      }
      if (existing) return current.filter((reference) => reference !== existing)
      return current.length < turnReferenceLimit ? [...current, fullReference] : current
    })
  }

  useEffect(() => {
    const controller = new AbortController()
    getProject(projectId, controller.signal).then((project) => {
      if (!controller.signal.aborted) setDetail({ kind: 'ready', project })
    }).catch((error: unknown) => {
      if (controller.signal.aborted) return
      const message = error instanceof ProjectApiError && error.status === 404
        ? '找不到此项目，请检查链接或从项目列表打开。'
        : errorMessage(error)
      setDetail({ kind: 'error', message })
    })
    return () => controller.abort()
  }, [projectId, retry])

  const resolvedTab: ProjectDomainTab = detail.kind === 'ready' && activeTab === 'workflow' && !hasWorkflow
    ? 'overview'
    : activeTab

  useEffect(() => {
    if (detail.kind !== 'ready') return
    setVisitedTabs((previous) => {
      if (previous.has(resolvedTab)) return previous
      const next = new Set(previous)
      next.add(resolvedTab)
      return next
    })
  }, [detail.kind, resolvedTab])

  const fragmentTab = tabFromHash(fragment.hash)
  const canFocus = fragmentTab === resolvedTab || (fragmentTab === 'conversation' && copilotOpen)
  const selector = detail.kind === 'ready' && canFocus ? `#${CSS.escape(fragmentId(fragment.hash))}` : undefined
  usePanelFocus(workspace, selector, fragment)

  if (detail.kind === 'loading') {
    return (
      <div className="project-tab-body">
        <LoadingState message={t(locale, 'details.loading')} />
      </div>
    )
  }
  if (detail.kind === 'error') {
    return (
      <div className="project-tab-body">
        <RequestError message={detail.message} onRetry={() => {
          setDetail({ kind: 'loading' })
          setRetry((value) => value + 1)
        }} />
      </div>
    )
  }

  const { project } = detail
  const hasLiterature = project.templateId === 'literature_review' || project.templateId === 'paper'
    || project.templateId === 'topic' || project.templateId === 'proposal'
    || project.templateId === 'course_paper' || project.templateId === 'course_report'
    || project.templateId === 'full_research' || project.templateId === 'chinese_paper'
    || project.templateId === 'humanities_paper' || project.templateId === 'thesis'
    || project.templateId === 'existing_materials' || project.templateId === 'complex_network'

  const effectiveTab: ProjectDomainTab = resolvedTab
  const showDockedCopilot = copilotOpen && effectiveTab !== 'conversation'
  const isTabMounted = (tab: ProjectDomainTab) => effectiveTab === tab || visitedTabs.has(tab)

  const tabs: Array<{ id: ProjectDomainTab; label: string; icon: typeof OverviewIcon; badge?: number }> = [
    { id: 'overview', label: t(locale, 'tab.overview'), icon: OverviewIcon },
    ...(hasWorkflow ? [{ id: 'workflow' as const, label: t(locale, 'tab.workflow'), icon: WorkflowIcon }] : []),
    { id: 'manuscript', label: t(locale, 'tab.manuscript'), icon: ManuscriptIcon, badge: manuscriptSelections.length || undefined },
    { id: 'materials', label: t(locale, 'tab.materials'), icon: MaterialsIcon, badge: references.length || undefined },
    { id: 'compute', label: t(locale, 'tab.compute'), icon: LabIcon },
    { id: 'diagrams', label: t(locale, 'tab.diagrams'), icon: DiagramIcon, badge: bundleItems.length || undefined },
    { id: 'conversation', label: t(locale, 'tab.conversation'), icon: ChatIcon },
    { id: 'settings', label: t(locale, 'tab.settings'), icon: SettingsIcon },
  ]

  const conversationElement = (
    <Conversation
      projectId={project.projectId}
      defaultTurnMode={project.defaultTurnMode}
      autoFocus={launch?.startMode === 'collaborate'}
      references={references}
      onClearReferences={clearReferences}
      manuscriptSelections={manuscriptSelections}
      onClearManuscriptSelections={clearManuscriptSelections}
      onWorkflowConfirmed={refreshWorkflow}
      taskSync={taskSync}
    />
  )

  return (
    <div ref={workspace} className="workspace-split" data-copilot-open={showDockedCopilot} onClick={handleFragmentNavigation}>
      <div className="workspace-primary-col">
        {/* Project Context Banner & Horizontal Domain Tab Rail */}
        <header className="project-banner">
          <div className="project-banner-top">
            <div className="project-banner-heading">
              <h2 dir="auto">{project.displayName || project.title}</h2>
              <span className="badge badge-primary">{templateLabel(locale, project.templateId)}</span>
              {project.status === 'ARCHIVED'
                ? <span className="badge badge-warning">{t(locale, 'details.status.archived')}</span>
                : <span className="badge badge-success">{t(locale, 'details.status.ready')}</span>}
            </div>
            <div className="project-banner-meta">
              <span>{t(locale, 'details.revision')} #{project.revision}</span>
              <span aria-hidden="true">·</span>
              <ProjectDate value={project.createdAt} withTime />
            </div>
          </div>

          <div className="domain-tabbar" role="tablist" aria-label={t(locale, 'app.projectDetails')}>
            {tabs.map((tab) => {
              const IconComp = tab.icon
              return (
                <button
                  key={tab.id}
                  type="button"
                  role="tab"
                  className="domain-tab"
                  id={`project-tab-${tab.id}`}
                  aria-controls={isTabMounted(tab.id) ? `project-panel-${tab.id}` : undefined}
                  aria-selected={effectiveTab === tab.id}
                  onClick={() => selectTab(tab.id, { pushHistory: true })}
                >
                  <IconComp size={15} />
                  <span>{tab.label}</span>
                  {tab.badge ? <span className="badge badge-primary">{tab.badge}</span> : null}
                </button>
              )
            })}
          </div>
        </header>

        {/* Tabbed Domain Content (lazy-mounted on first visit; hidden preserves all in-memory drafts & state) */}
        <div className="project-tab-body">
          {/* 1. Overview & Memory */}
          {isTabMounted('overview') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-overview" aria-labelledby="project-tab-overview" hidden={effectiveTab !== 'overview'}>
              <dl className="project-properties">
                {project.displayName && project.displayName !== project.title && (
                  <div><dt>{t(locale, 'details.researchTitle')}</dt><dd dir="auto">{project.title}</dd></div>
                )}
                <div><dt>{t(locale, 'details.template')}</dt><dd>{templateLabel(locale, project.templateId)}</dd></div>
                {project.templateId === 'automatic_review' && project.reviewOptions && <>
                  <div><dt>最多审稿轮次</dt><dd>{project.reviewOptions.maxRounds} 轮</dd></div>
                  <div><dt>目标分数</dt><dd>{project.reviewOptions.targetScore} / 10 分</dd></div>
                </>}
                {project.goal && <div><dt>{t(locale, 'details.goal')}</dt><dd className="turn-content" dir="auto">{project.goal}</dd></div>}
                {project.deliverables && <div><dt>{t(locale, 'details.deliverables')}</dt><dd className="turn-content" dir="auto">{project.deliverables}</dd></div>}
                <div>
                  <dt>{t(locale, 'details.status')}</dt>
                  <dd>{project.status === 'ARCHIVED' ? t(locale, 'details.status.archived') : <span className="ready-label">{t(locale, 'details.status.ready')}</span>}</dd>
                </div>
                <div><dt>{t(locale, 'details.createdAt')}</dt><dd><ProjectDate value={project.createdAt} withTime /></dd></div>
                <div><dt>{t(locale, 'details.revision')}</dt><dd>{project.revision}</dd></div>
              </dl>
              {project.templateId === 'automatic_review' && project.reviewOptions?.reviewPrompt && (
                <details className="workflow-artifact-history">
                  <summary>默认审稿提示词（{project.reviewOptions.maxRounds} 轮 · 目标 {project.reviewOptions.targetScore} / 10 分）</summary>
                  <div className="workflow-run-history-content">
                    <p className="turn-content workspace-note" dir="auto" style={{ whiteSpace: 'pre-wrap' }}>
                      {project.reviewOptions.reviewPrompt}
                    </p>
                  </div>
                </details>
              )}
              {reviewLink && <ReviewNoticeDetail projectId={project.projectId} reviewLink={reviewLink} />}
              <ProjectMemorySummary projectId={project.projectId} />
              <ProjectTaskQueue projectId={project.projectId} active={effectiveTab === 'overview'} onStopped={refreshWorkflow} />
              <ProjectEventsPanel projectId={project.projectId} />
            </div>
          )}

          {/* 2. Automated Workflow */}
          {hasWorkflow && isTabMounted('workflow') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-workflow" aria-labelledby="project-tab-workflow" hidden={effectiveTab !== 'workflow'}>
              <WorkflowPanel
                projectId={project.projectId}
                templateId={templateId}
                refreshVersion={workflowRefresh + modelRevision}
                initialContestId={launch?.contestId}
                workflowRunLink={workflowRunLink}
                onDismissWorkflowRun={workflowRunLink ? () => onClearTarget?.(true) : undefined}
                acceptanceDraft={acceptanceDraft}
                onClearAcceptanceDraft={(openId) => setAcceptanceDraft((current) =>
                  current?.openId === openId ? undefined : current)}
                onWorkspaceFileSaved={addWorkspacePath}
                bundleSelection={bundleSelection}
              />
            </div>
          )}

          {/* 3. Manuscripts & Typesetting */}
          {isTabMounted('manuscript') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-manuscript" aria-labelledby="project-tab-manuscript" hidden={effectiveTab !== 'manuscript'}>
              <ManuscriptPanel
                projectId={project.projectId}
                publishedPaths={publishedPaths}
                onFileDeleted={(deletedPath) => setPublishedPaths((paths) => paths.filter((item) => item !== deletedPath))}
                manuscriptIntake={project.templateId === 'automatic_review'}
                manuscriptSelections={manuscriptSelections}
                onManuscriptSelection={addManuscriptSelection}
                references={references}
                bundleSelection={bundleSelection}
              />
            </div>
          )}

          {/* 4. Materials & Literature */}
          {isTabMounted('materials') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-materials" aria-labelledby="project-tab-materials" hidden={effectiveTab !== 'materials'}>
              <MaterialPanel
                key={project.projectId}
                projectId={project.projectId}
                onReference={toggleReference}
                onPdfQuote={addPdfQuote}
                onWordQuote={addWordQuote}
                references={references}
                allowSoftwareFolder={project.templateId === 'software_registration'}
                bundleSelection={bundleSelection}
              />
              {hasLiterature && <LiteraturePanel projectId={project.projectId} />}
            </div>
          )}

          {/* 5. Lab, Compute & Survey */}
          {isTabMounted('compute') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-compute" aria-labelledby="project-tab-compute" hidden={effectiveTab !== 'compute'}>
              <TaskPanel projectId={project.projectId} taskLink={taskLink} sync={taskSync} onReportSaved={addWorkspacePath} />
              <RestrictedScriptPanel projectId={project.projectId} onArtifactPublished={addWorkspacePath} />
              {project.templateId === 'interactive_survey' && (
                <QuestionnairePanel projectId={project.projectId} archived={project.status === 'ARCHIVED'} />
              )}
              <SurveyPanel projectId={project.projectId} />
            </div>
          )}

          {/* 6. Diagrams & Output Artifacts */}
          {isTabMounted('diagrams') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-diagrams" aria-labelledby="project-tab-diagrams" hidden={effectiveTab !== 'diagrams'}>
              <DiagramPanel projectId={project.projectId} />
              <ProjectArtifacts projectId={project.projectId} bundleSelection={bundleSelection} />
              {project.templateId === 'engineering_project' && (
                <EngineeringPreview
                  key={`${project.projectId}:${project.status}`}
                  projectId={project.projectId}
                  archived={project.status === 'ARCHIVED'}
                />
              )}
            </div>
          )}

          {/* 7. Full-Width Conversation Tab (mounted when not docked in right copilot pane) */}
          {(isTabMounted('conversation') || showDockedCopilot) && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-conversation" aria-labelledby="project-tab-conversation" hidden={effectiveTab !== 'conversation'}>
              {!showDockedCopilot && conversationElement}
            </div>
          )}

          {/* 8. Project Administration & Settings */}
          {isTabMounted('settings') && (
            <div className="project-tab-panel" role="tabpanel" id="project-panel-settings" aria-labelledby="project-tab-settings" hidden={effectiveTab !== 'settings'}>
              <ProjectAdministration
                project={project}
                onUpdated={(updated) => {
                  setDetail({ kind: 'ready', project: updated })
                  onUpdated(updated)
                }}
                onDeleted={onDeleted}
              />
            </div>
          )}
        </div>
      </div>

      {/* Optional Right-Hand Docked AI Copilot Split Pane */}
      {showDockedCopilot && (
        <>
          <div className="copilot-backdrop" onClick={onToggleCopilot} aria-hidden="true" />
          <aside className="copilot-pane" aria-label={t(locale, 'shell.copilotTitle')}>
            <header className="copilot-pane-header">
              <span className="copilot-pane-title">
                <SparkleIcon size={15} />
                <span>{t(locale, 'shell.copilotTitle')}</span>
              </span>
              {onToggleCopilot && (
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={t(locale, 'shell.copilotClose')}
                  title={t(locale, 'shell.copilotClose')}
                  onClick={onToggleCopilot}
                >
                  <CloseIcon size={15} />
                </button>
              )}
            </header>
            <div className="copilot-pane-body">
              {conversationElement}
            </div>
          </aside>
        </>
      )}
    </div>
  )
}
