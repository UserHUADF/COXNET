import { useId, useState } from 'react'
import { useLocale, workflowStepTitle } from './i18n'
import { initialCourseDraft, prepareCourse, WorkflowCourseOptions } from './WorkflowCourseOptions'
import { useNetworkPreview, WorkflowNetworkOptions } from './WorkflowNetworkOptions'
import type { NetworkDraft } from './WorkflowNetworkOptions'
import { initialPatentDraft, preparePatent, WorkflowPatentOptions } from './WorkflowPatentOptions'
import { initialProposalDraft, prepareProposal, WorkflowProposalOptions } from './WorkflowProposalOptions'
import { initialSoftwareDraft, prepareSoftware, WorkflowSoftwareOptions } from './WorkflowSoftwareOptions'
import { WorkflowModelFields, WorkflowPlanFields, WorkflowRangeField } from './WorkflowPlanFields'
import type { StartWorkflowInput, WorkflowModelId, WorkflowSnapshot } from './workflow'
import {
  canRunSteps, executionRange, launchReadiness, localEndpoint, planWorkflow, selectedModels, validateStartFields, workflowActions,
} from './workflowPlan'
import type { WorkflowTemplate } from './workflowPlan'

export function WorkflowStartForm({ projectId, templateId, snapshot, initialContestId, blocked, pending, retry,
  onStart, onRevise, onRefresh, onWorkspaceFileSaved }: {
  projectId: string
  templateId: WorkflowTemplate
  snapshot: WorkflowSnapshot
  initialContestId?: string
  blocked: boolean
  pending: boolean
  retry: boolean
  onStart: (input: Omit<StartWorkflowInput, 'requestId'>) => Promise<boolean>
  onRevise: () => void
  onRefresh: () => void
  onWorkspaceFileSaved: (path: string) => void
}) {
  const headingId = useId()
  const locale = useLocale()
  const en = locale === 'en'
  const isReview = templateId === 'literature_review'
  const isNetwork = templateId === 'complex_network'
  const isPaper = templateId === 'paper' || isNetwork
  const isTopic = templateId === 'topic'
  const courseTemplate = templateId === 'course_paper' || templateId === 'course_report' ? templateId : null
  const isProposal = templateId === 'proposal'
  const isSoftware = templateId === 'software_registration'
  const isPatent = templateId === 'patent_disclosure'
  const isMathModeling = templateId === 'math_modeling'
  const defaultCheckpoints = snapshot.defaultCheckpoints ?? (isSoftware || isPatent || isNetwork)
  const defaultRetries = snapshot.defaultMaxStepRetries ?? 2
  const [preferredModelId, setPreferredModelId] = useState<WorkflowModelId>()
  const [stepModelChoices, setStepModelChoices] = useState(() => new Map<string, WorkflowModelId>())
  const [checkpoints, setCheckpoints] = useState(defaultCheckpoints)
  const [targetPaperCount, setTargetPaperCount] = useState('20')
  const [paperLanguage, setPaperLanguage] = useState<'zh' | 'en'>('zh')
  const [paperOutline, setPaperOutline] = useState('')
  const [network, setNetwork] = useState<NetworkDraft>({ directed: false, receipts: [] })
  const networkPreview = useNetworkPreview(projectId, network)
  const [uploadingEdges, setUploadingEdges] = useState(false)
  const [topicRequirements, setTopicRequirements] = useState('')
  const [proposalDraft, setProposalDraft] = useState(initialProposalDraft)
  const [courseDraft, setCourseDraft] = useState(() => initialCourseDraft(courseTemplate))
  const [softwareDraft, setSoftwareDraft] = useState(initialSoftwareDraft)
  const [patentDraft, setPatentDraft] = useState(initialPatentDraft)
  const [preferredContestId, setPreferredContestId] = useState(initialContestId ?? '')
  const [skippedSteps, setSkippedSteps] = useState<string[]>([])
  const [customStepOrder, setCustomStepOrder] = useState<string[]>([])
  const [maxStepRetriesText, setMaxStepRetriesText] = useState(String(defaultRetries))
  const defaultEndpoint = () => localEndpoint(snapshot, executionRange(snapshot.steps, ''))?.key ?? ''
  const [throughStep, setThroughStep] = useState(defaultEndpoint)

  // Preserve the author's brief, language and template preferences across runs.
  // Clear run-specific model choices and evidence only after an acknowledged start.
  if (!workflowActions(snapshot.run).canStart) return null
  const disabled = blocked || retry
  const plan = planWorkflow(snapshot, customStepOrder, skippedSteps, throughStep)
  const modelOptions = snapshot.modelOptions ?? []
  const startModel = modelOptions.find(({ id }) => id === preferredModelId) ?? modelOptions[0]
  const modelSteps = modelOptions.length > 1 ? plan.steps.filter((step) => step.requiresModel) : []
  const { target, requirements, retries, invalidTarget, invalidRequirements, invalidOutline, invalidRetries } =
    validateStartFields(templateId, { targetPaperCount, topicRequirements, paperOutline, maxStepRetries: maxStepRetriesText })
  const proposal = isProposal ? prepareProposal(proposalDraft) : undefined
  const course = courseTemplate ? prepareCourse(courseTemplate, courseDraft) : undefined
  const software = isSoftware ? prepareSoftware(softwareDraft) : undefined
  const patent = isPatent ? preparePatent(patentDraft) : undefined
  const contests = snapshot.contests ?? []
  const selectedContest = isMathModeling
    ? (contests.find((item) => item.id === preferredContestId) ?? contests[0])
    : undefined
  const invalidSettings = invalidTarget || invalidRequirements || invalidOutline || invalidRetries
    || proposal?.valid === false || course?.valid === false || software?.valid === false || !!patent?.descriptionError
  const checkingNetwork = isNetwork && (uploadingEdges || (!!network.file && !networkPreview.profile && !networkPreview.error))
  const invalidNetwork = isNetwork && !!network.file && !!networkPreview.error
  const { callsLeft, lowBudget, missingSources } = launchReadiness(snapshot, templateId, plan.modelCount)
  const localEnd = localEndpoint(snapshot, plan.range)
  const ready = canRunSteps(snapshot, plan.range.selected)
  const cannotStart = !ready || (!retry && (invalidSettings || checkingNetwork || invalidNetwork
    || plan.invalidOrder || missingSources))
  let modelInputNotice: string | undefined
  if (isNetwork) {
    modelInputNotice = en
      ? 'The model receives your research brief, verified source metadata, file names and versions, network summaries and any selected comparison results.'
      : '研究模型将收到研究要求、已核验文献元数据、文件名与版本信息、网络统计摘要和所选的配对实验结果。'
  } else if (isPatent) {
    modelInputNotice = en
      ? 'When drafting the technical solution and disclosure, the solution title, description, and selected material excerpts are sent to the research model.'
      : '编写技术方案草案和交底稿时，技术方案名称、技术说明及所选资料的文字节选会发送给研究模型。'
  } else if (isSoftware) {
    modelInputNotice = en
      ? 'When drafting the user manual, the software name, version, description, and selected document excerpts are sent to the research model. Source code is processed locally.'
      : '编制操作手册时，软件名称、版本、说明、资料信息和说明文档节选会发送给研究模型。源码正文用于在本机整理程序材料。'
  } else if (courseTemplate) {
    modelInputNotice = en
      ? 'Once started, additional requirements, selected material excerpts, and verified literature metadata are sent to the research model.'
      : '启动后，补充要求、所选资料的文字节选和本轮文献元数据会发送给研究模型。'
  }

  function updateStepModel(key: string, model?: WorkflowModelId) {
    setStepModelChoices((current) => {
      const next = new Map(current)
      if (model) next.set(key, model)
      else next.delete(key)
      return next
    })
  }

  async function start() {
    if (blocked || cannotStart) return
    const started = await onStart({
      checkpoints, modelId: startModel?.id,
      stepModelIds: selectedModels(modelSteps, stepModelChoices),
      targetPaperCount: isReview ? target : undefined,
      paper: isPaper ? { language: paperLanguage, outline: paperOutline } : undefined,
      networkVersionId: isNetwork ? network.file?.versionId : undefined,
      networkDirected: isNetwork && network.file ? network.directed : undefined,
      networkOptions: isNetwork && network.file ? networkPreview.options : undefined,
      evidenceTaskIds: isNetwork && network.receipts.length ? network.receipts.map((task) => task.taskId) : undefined,
      topic: isTopic ? { requirements: requirements || undefined } : undefined,
      proposal: proposal?.options,
      course: course?.options,
      software: software?.options,
      patent: patent?.options,
      contestId: selectedContest?.id,
      skippedSteps: plan.omitted.length ? plan.omitted : undefined,
      stepOrder: plan.stepOrder,
      maxStepRetries: retries !== defaultRetries ? retries : undefined,
      throughStep: throughStep || undefined,
    })
    if (!started) return
    setThroughStep(defaultEndpoint())
    setPreferredModelId(undefined)
    setStepModelChoices(new Map())
    setCheckpoints(defaultCheckpoints)
    setSkippedSteps([])
    setCustomStepOrder([])
    setMaxStepRetriesText(String(defaultRetries))
    if (courseTemplate) setCourseDraft(initialCourseDraft(courseTemplate))
    if (isSoftware) setSoftwareDraft(initialSoftwareDraft())
    if (isPatent) setPatentDraft(initialPatentDraft())
    if (isNetwork) setNetwork({ directed: false, receipts: [] })
  }

  return <div className="workflow-controls">
    {snapshot.run && <h5>{en ? 'New run settings' : '新一轮设置'}</h5>}
    {!snapshot.modelConfigured && <p className="workflow-note workflow-unavailable">
      {isNetwork && snapshot.localRanges ? (en ? 'Run a local experiment with an edge list. Start with the network data check, then supply manuscripts step by step or connect a model for writing.'
        : '载入边表即可在本机运行实验。工作流可先执行网络数据体检，再逐步验收自己的 Markdown 稿件，或连接模型自动写作。')
        : snapshot.localRanges && plan.range.steps[0]?.requiresModel === false
          ? (en ? 'Run the local steps first. Connect a model before continuing to the writing steps.'
            : '可先运行本机步骤。继续到模型步骤前，请配置研究模型。')
          : (en ? 'You can prepare the settings now. Connect a model and refresh before starting.'
            : '可先准备本轮设置。启动前请配置研究模型并刷新工作流状态。')}
    </p>}
    {startModel && <WorkflowModelFields options={modelOptions} selected={startModel} steps={modelSteps}
      choices={stepModelChoices} disabled={disabled} onModel={setPreferredModelId} onStepModel={updateStepModel} />}
    {courseTemplate && course && <WorkflowCourseOptions projectId={projectId} templateId={courseTemplate}
      draft={courseDraft} errors={course.errors} disabled={disabled} onChange={setCourseDraft} />}
    {software && <WorkflowSoftwareOptions projectId={projectId} draft={softwareDraft}
      errors={software.errors} disabled={disabled} onChange={setSoftwareDraft} />}
    {patent && <WorkflowPatentOptions projectId={projectId} draft={patentDraft}
      descriptionError={patent.descriptionError} disabled={disabled} onChange={setPatentDraft} />}
    {proposal && <WorkflowProposalOptions draft={proposalDraft} errors={proposal.errors}
      disabled={disabled} onChange={setProposalDraft} />}
    {isMathModeling && contests.length > 0 && selectedContest && (
      <div className="field">
        <label htmlFor={`${headingId}-contest`}>{en ? 'Math Modeling Contest Specification' : '数学建模竞赛规格'}</label>
        <select id={`${headingId}-contest`} value={selectedContest.id} disabled={disabled}
          aria-describedby={`${headingId}-contest-help`}
          onChange={(event) => {
            setPreferredContestId(event.currentTarget.value)
          }}>
          {contests.map((item) => (
            <option key={item.id} value={item.id}>
              {en
                ? `${item.name} (${item.language === 'en' ? 'English' : 'Chinese'} · ${item.ruleYear})`
                : `${item.name}（${item.language === 'en' ? '英文' : '中文'} · ${item.ruleYear}）`}
            </option>
          ))}
        </select>
        <p className="workflow-note" id={`${headingId}-contest-help`}>
          {en
            ? `Default language: ${selectedContest.language === 'en' ? 'English' : 'Chinese'} · Rules verified: ${selectedContest.verifiedAt} · Reminders: ${selectedContest.reminders.join('; ')}`
            : `默认语言：${selectedContest.language === 'en' ? '英文' : '中文'} · 规则校验：${selectedContest.verifiedAt} · 交付提醒：${selectedContest.reminders.join('；')}`}
        </p>
      </div>
    )}
    {isNetwork && <WorkflowNetworkOptions projectId={projectId} draft={network} preview={networkPreview}
      disabled={disabled} uploading={uploadingEdges}
      onUploading={setUploadingEdges} onSaved={onWorkspaceFileSaved} onChange={setNetwork} />}
    {isTopic && <div className="field workflow-topic-requirements">
      <label htmlFor={`${headingId}-topic-requirements`}>{en ? 'Topic Requirements' : '选题要求'}</label>
      <textarea id={`${headingId}-topic-requirements`} rows={3} value={topicRequirements}
        readOnly={disabled} aria-invalid={invalidRequirements || undefined}
        aria-describedby={`${headingId}-topic-input`} onChange={(event) => setTopicRequirements(event.currentTarget.value)} />
      <p id={`${headingId}-topic-input`} className={invalidRequirements ? 'form-error' : 'workflow-note'}>
        {invalidRequirements
          ? (en ? 'Topic requirements must be within 4 KiB without null characters.' : '选题要求须为 4 KiB 以内且不含空字符。')
          : (en ? 'Optional, up to 4 KiB (UTF-8). Sent to the research model along with verified literature metadata.' : '选填，最多 4 KiB（UTF-8）。选题要求和本轮文献元数据将发送给研究模型。')}
      </p>
    </div>}
    {isReview && <div className="field">
      <label htmlFor={`${headingId}-papers`}>{en ? 'Max Literature Sources to Include' : '纳入文献数量上限'}</label>
      <input id={`${headingId}-papers`} type="number" min={10} max={80} step={1} value={targetPaperCount}
        disabled={disabled} aria-invalid={invalidTarget || undefined} aria-describedby={`${headingId}-sources`}
        onChange={(event) => setTargetPaperCount(event.currentTarget.value)} />
      <p className={invalidTarget ? 'form-error' : 'workflow-note'} id={`${headingId}-sources`}>
        {en ? 'Choose an integer from 10 to 80. Sources are included from most recently verified first.' : '纳入上限须为 10 至 80 的整数。当前文献库按核验时间从近到远纳入。'}
      </p>
    </div>}
    {isPaper && <>
      <div className="field">
        <label htmlFor={`${headingId}-language`}>{en ? 'Writing Language' : '写作语言'}</label>
        <select id={`${headingId}-language`} value={paperLanguage} disabled={disabled}
          onChange={(event) => setPaperLanguage(event.currentTarget.value === 'en' ? 'en' : 'zh')}>
          <option value="zh">{en ? 'Chinese' : '中文'}</option>
          <option value="en">{en ? 'English' : '英文'}</option>
        </select>
      </div>
      <div className="field">
        <label htmlFor={`${headingId}-outline`}>{isNetwork
          ? (en ? 'Research question or existing outline (optional)' : '研究方向或已有大纲（可选）')
          : (en ? 'Existing Outline (Optional)' : '已有大纲（可选）')}</label>
        <textarea id={`${headingId}-outline`} rows={4} value={paperOutline}
          readOnly={disabled} aria-invalid={invalidOutline || undefined}
          aria-describedby={`${headingId}-paper-input`}
          onChange={(event) => setPaperOutline(event.currentTarget.value)} />
        <p className={invalidOutline ? 'form-error' : 'workflow-note'} id={`${headingId}-paper-input`}>
          {invalidOutline ? (en
            ? 'The outline must fit within 16 KiB (UTF-8) and contain no null characters.'
            : '大纲按 UTF-8 编码不得超过 16 KiB，且不能包含空字符。')
            : isNetwork ? (en
            ? 'Describe what nodes and edges mean, time windows, weights, comparisons and target journal. At eligible steps you can use your own Markdown.'
            : '可说明节点与边的实际含义、时间窗口、权重、对照方法和目标期刊。支持验收的步骤可采用自己保存的 Markdown 稿件。')
            : (en ? 'The outline and up to 20 most recently verified sources will be sent to the model.' : '大纲与最近核验的最多 20 条文献将随本轮写作请求发给模型。')}
        </p>
      </div>
    </>}
    <WorkflowPlanFields templateId={templateId} plan={plan} disabled={disabled} checkpoints={checkpoints}
      onOrder={setCustomStepOrder} onSkip={setSkippedSteps} onCheckpoints={setCheckpoints} />
    <div className="workflow-range-settings">
      <WorkflowRangeField range={plan.range} disabled={disabled} onChange={setThroughStep} />
      <div className="field">
        <label htmlFor={`${headingId}-max-retries`}>{en ? 'Max retries per failed step' : '单步失败重试上限'}</label>
        <input id={`${headingId}-max-retries`} type="number" min={1} max={5} step={1}
          value={maxStepRetriesText} disabled={disabled} aria-invalid={invalidRetries || undefined}
          aria-describedby={`${headingId}-retry-help`}
          onChange={(event) => setMaxStepRetriesText(event.currentTarget.value)} />
        <p id={`${headingId}-retry-help`} className={invalidRetries ? 'form-error' : 'workflow-note'}>
          {en ? `Enter an integer from 1 to 5. Default ${defaultRetries}.` : `1 至 5 的整数，默认 ${defaultRetries} 次。`}
        </p>
      </div>
    </div>
    <div className="workflow-preflight" id={`${headingId}-preflight`} role="status">
      {plan.range.valid && !plan.invalidOrder && <strong>{en
        ? `Selected range · ${plan.range.selected.length} steps · ${plan.modelCount} model · ${plan.range.selected.length - plan.modelCount} local`
        : `本次范围共 ${plan.range.selected.length} 步 · 模型 ${plan.modelCount} 步 · 本机 ${plan.range.selected.length - plan.modelCount} 步`}</strong>}
      {isSoftware && plan.range.selected.some((step) => step.key === 'program') && <p className="workflow-note">{en
        ? 'The estimate includes sample generation. If source code is found, program materials are assembled locally and this model call is skipped.'
        : '预估包含生成示例的步骤。检查到真实源码后，程序材料会在本机整理，省去该次模型调用。'}</p>}
      {retry && <p className="workflow-note">{en
        ? 'Start was not confirmed. Retry with the same request or refresh to review the run before editing.'
        : '启动结果尚未确认。重试会沿用原请求。如需修改参数，请先刷新核对运行状态。'}</p>}
      {!retry && (invalidSettings || invalidNetwork || plan.invalidOrder || !plan.range.valid) && <p className="form-error">
        {en ? 'Resolve the highlighted settings before starting.' : '请先修正上方标出的设置。'}
      </p>}
      {checkingNetwork && <p className="workflow-note">{en
        ? 'Waiting for the upload and local checks to finish.' : '等待边表上传和本机检查完成。'}</p>}
      {snapshot.verifiedSourceCount !== undefined && <p className="workflow-note">
        {en ? `Verified sources in this project · ${snapshot.verifiedSourceCount}`
          : `项目已核验文献 ${snapshot.verifiedSourceCount} 条`}
      </p>}
      {missingSources && <p className="workflow-warning">{en
        ? 'Verify and save at least one source in Materials & Literature, then refresh the workflow.'
        : '请先到「资料与文献」核验并保存至少一条文献，再刷新工作流状态。'}</p>}
      {snapshot.maxModelRuns === 0 && <p className="workflow-note">
        {en ? 'No project limit on model runs.' : '项目未设置模型运行次数上限。'}
      </p>}
      {callsLeft !== undefined && <p className={lowBudget ? 'workflow-warning' : 'workflow-note'}>
        {en ? `Project model runs remaining · ${callsLeft} / ${snapshot.maxModelRuns}`
          : `项目模型运行次数剩余 ${callsLeft} / ${snapshot.maxModelRuns}`}
        {lowBudget && (en ? '. This range may pause at the limit. Adjust it in Project Settings.'
          : '。本次范围可能因额度用尽而暂停，可在「项目设置」中调整。')}
      </p>}
      {!ready && plan.range.valid && !snapshot.modelConfigured && <p className="workflow-warning">{en
        ? 'Connect a model and refresh to run this range.' : '当前范围需要模型，请配置后刷新工作流状态。'}</p>}
      {ready && !plan.modelCount && <p className="workflow-note">{en
        ? 'This range runs locally without a model call.' : '本次范围仅在本机执行，不调用模型。'}</p>}
      {plan.modelCount > 0 && modelInputNotice && <p className="workflow-note">{modelInputNotice}</p>}
    </div>
    <div className="workflow-actions">
      <button className="button primary" type="button" disabled={cannotStart || (blocked && !pending)}
        aria-disabled={pending} aria-describedby={`${headingId}-preflight`} onClick={() => void start()}>
        {pending ? (en ? 'Starting…' : '正在启动…')
          : retry ? (en ? 'Retry Start' : '重试启动')
          : snapshot.run ? (en ? 'Start New Run' : '开始新一轮')
          : (en ? 'Start Workflow' : '启动工作流')}
      </button>
      {localEnd && <button className="button outline" type="button" disabled={disabled}
        onClick={() => setThroughStep(localEnd.key)}>
        {en ? `Set local endpoint to “${workflowStepTitle(locale, localEnd.title)}”`
          : `改为仅运行至本机步骤「${localEnd.title}」`}
      </button>}
      {(missingSources || !snapshot.modelConfigured || lowBudget) && !retry &&
        <button className="button outline" type="button" disabled={blocked} onClick={onRefresh}>
          {en ? 'Refresh checks' : '刷新检查结果'}
        </button>}
      {retry && <button className="button outline" type="button" disabled={blocked} onClick={onRevise}>
        {en ? 'Refresh and edit settings' : '刷新后修改设置'}
      </button>}
    </div>
  </div>
}
