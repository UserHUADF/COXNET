package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"research-agent/internal/executor"
)

const (
	workflowStart          = "start"
	workflowContinue       = "continue"
	workflowRerun          = "rerun"
	workflowSkip           = "skip"
	workflowPause          = "pause"
	workflowCancel         = "cancel"
	workflowPausing        = "PAUSING"
	workflowPaused         = "PAUSED"
	workflowDone           = "COMPLETED"
	workflowImported       = "IMPORTED"
	workflowWaiting        = "WAITING_CHECKPOINT"
	workflowRangeCompleted = "RANGE_COMPLETED"
	workflowStepStale      = "STALE"
	workflowThroughLast    = -1
)

var (
	errWorkflowState      = errors.New("workflow action is invalid in the current state")
	errWorkflowRange      = errors.New("invalid workflow range")
	errWorkflowStep       = errors.New("unknown workflow step")
	errWorkflowDependency = errors.New("a preceding workflow step is not complete")
	errReviewSources      = errors.New("literature review needs at least one verified work")
	errReviewTarget       = errors.New("invalid literature source target")
)

const experimentSchema = `
	CREATE TABLE experiment_runs (
		ordinal INTEGER PRIMARY KEY,
		run_id TEXT NOT NULL UNIQUE,
		project_id TEXT NOT NULL REFERENCES projects(project_id),
		revision INTEGER NOT NULL DEFAULT 1,
		status TEXT NOT NULL,
		step_no INTEGER NOT NULL DEFAULT 0,
		checkpoints INTEGER NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX experiment_latest ON experiment_runs(project_id, ordinal DESC);
	CREATE TABLE experiment_requests (
		project_id TEXT NOT NULL REFERENCES projects(project_id),
		request_id TEXT NOT NULL,
		run_id TEXT NOT NULL REFERENCES experiment_runs(run_id),
		action TEXT NOT NULL,
		expected_revision INTEGER NOT NULL,
		PRIMARY KEY (project_id, request_id)
	);
	ALTER TABLE tasks ADD COLUMN experiment_run_id TEXT REFERENCES experiment_runs(run_id);
	ALTER TABLE tasks ADD COLUMN experiment_step INTEGER;
	CREATE INDEX experiment_tasks ON tasks(experiment_run_id, experiment_step, ordinal DESC);
	PRAGMA user_version = 4;
`

const workflowSchema = `
	ALTER TABLE experiment_runs RENAME TO workflow_runs;
	ALTER TABLE experiment_requests RENAME TO workflow_requests;
	ALTER TABLE tasks RENAME COLUMN experiment_run_id TO workflow_run_id;
	ALTER TABLE tasks RENAME COLUMN experiment_step TO workflow_step;
	ALTER TABLE workflow_runs ADD COLUMN workflow_key TEXT NOT NULL DEFAULT 'experiment-v1';
	ALTER TABLE workflow_runs ADD COLUMN evidence_json TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE workflow_runs ADD COLUMN target_paper_count INTEGER NOT NULL DEFAULT 0;
	PRAGMA user_version = 11;
`

const workflowRangeSchema = `
	ALTER TABLE workflow_runs ADD COLUMN range_start INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE workflow_runs ADD COLUMN range_end INTEGER NOT NULL DEFAULT -1;
	ALTER TABLE workflow_requests ADD COLUMN through_step TEXT NOT NULL DEFAULT '';
	PRAGMA user_version = 19;
`

const workflowRerunSchema = `
	ALTER TABLE tasks ADD COLUMN workflow_superseded INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE workflow_requests ADD COLUMN step_key TEXT NOT NULL DEFAULT '';
	PRAGMA user_version = 20;
`

type WorkflowScope struct {
	StartStep string `json:"startStep"`
	EndStep   string `json:"endStep"`
}

type WorkflowRun struct {
	networkTable
	RunID               string                 `json:"runId"`
	WorkflowKey         string                 `json:"workflowKey"`
	ProjectTitle        string                 `json:"projectTitle,omitempty"`
	Revision            int                    `json:"revision"`
	Status              string                 `json:"status"`
	Checkpoints         bool                   `json:"checkpoints"`
	ConfirmEachStep     bool                   `json:"confirmEachStep,omitempty"`
	CreatedAt           string                 `json:"createdAt"`
	TargetPaperCount    int                    `json:"targetPaperCount,omitempty"`
	SourceCount         int                    `json:"sourceCount,omitempty"`
	Language            string                 `json:"language,omitempty"`
	Scope               WorkflowScope          `json:"scope"`
	Steps               []WorkflowStep         `json:"steps"`
	AcceptStepKey       string                 `json:"acceptStepKey,omitempty"`
	SkipStepKey         string                 `json:"skipStepKey,omitempty"`
	TopicChoice         *topicChoice           `json:"topicChoice,omitempty"`
	Proposal            *proposalTargets       `json:"proposal,omitempty"`
	Course              *courseSettings        `json:"course,omitempty"`
	Software            *softwareSettings      `json:"software,omitempty"`
	Patent              *patentSettings        `json:"patent,omitempty"`
	Contest             *mathModelingContest   `json:"contest,omitempty"`
	SkippedSteps        []string               `json:"skippedSteps,omitempty"`
	StepOrder           []string               `json:"stepOrder,omitempty"`
	MaxStepRetries      int                    `json:"maxStepRetries,omitempty"`
	EvidenceTasks       []workflowEvidenceTask `json:"evidenceTasks,omitempty"`
	Model               string                 `json:"model,omitempty"`
	ReasoningEffort     string                 `json:"reasoningEffort,omitempty"`
	modelID             string
	modelConnection     string
	stepModels          workflowStepModels
	step                int
	rangeStart          int
	rangeEnd            int
	stepTaskID          string
	templateCheckpoints bool
	selectedTopic       int
	optionsJSON         string
	rangeSourceTurnID   string
}

type WorkflowStep struct {
	projectTemplateStep
	TaskID          string                  `json:"taskId,omitempty"`
	Status          string                  `json:"status"`
	Message         string                  `json:"message,omitempty"`
	ArtifactID      string                  `json:"artifactId,omitempty"`
	ArtifactName    string                  `json:"artifactName,omitempty"`
	ArtifactSize    *int64                  `json:"artifactSize,omitempty"`
	ArtifactCount   int                     `json:"artifactCount,omitempty"`
	NetworkResults  bool                    `json:"networkResults,omitempty"`
	Rerunnable      bool                    `json:"rerunnable,omitempty"`
	Source          *workflowArtifactSource `json:"source,omitempty"`
	Model           string                  `json:"model,omitempty"`
	ReasoningEffort string                  `json:"reasoningEffort,omitempty"`
}

type workflowRequest struct {
	RequestID        string           `json:"requestId"`
	RunID            string           `json:"runId"`
	ExpectedRevision int              `json:"expectedRevision"`
	Checkpoints      *bool            `json:"checkpoints"`
	ThroughStep      string           `json:"throughStep"`
	StepKey          string           `json:"stepKey"`
	Reason           string           `json:"reason"`
	CandidateNumber  int              `json:"candidateNumber"`
	TargetPaperCount int              `json:"targetPaperCount"`
	Paper            *paperOptions    `json:"paper"`
	Topic            *topicOptions    `json:"topic"`
	Proposal         *proposalOptions `json:"proposal"`
	Course           *courseOptions   `json:"course"`
	Software         *softwareOptions `json:"software"`
	Patent           *patentOptions   `json:"patent"`
	ContestID        string           `json:"contestId"`
	SkippedSteps     []string         `json:"skippedSteps"`
	StepOrder        []string         `json:"stepOrder"`
	MaxStepRetries   int              `json:"maxStepRetries"`
	EvidenceTaskIDs  []string         `json:"evidenceTaskIds"`
	NetworkVersionID string           `json:"networkVersionId,omitempty"`
	NetworkDirected  bool             `json:"networkDirected,omitempty"`
	NetworkOptions   networkOptions   `json:"networkOptions,omitzero"`
	networkFile      *WorkspaceFile
	ModelID          string            `json:"modelId"`
	StepModelIDs     map[string]string `json:"stepModelIds"`
	sourceTurnID     string
	workflowKey      string
	models           workflowModels
}

func (s *Store) latestWorkflow(ctx context.Context, projectID string) (WorkflowRun, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowRun{}, err
	}
	defer tx.Rollback()
	return readWorkflow(ctx, tx, projectID, "")
}

func workflowRunStatus(status string) string {
	// The first archive importer stored imported runs with the task success status.
	if status == taskSucceeded {
		return workflowImported
	}
	return status
}

func readWorkflow(ctx context.Context, tx *sql.Tx, projectID, runID string) (WorkflowRun, error) {
	var run WorkflowRun
	var skipReason, mode, stepModelsJSON string
	err := tx.QueryRowContext(ctx, `SELECT w.run_id, w.workflow_key, w.revision, w.status, w.checkpoints, w.created_at, w.step_no,
		w.target_paper_count, json_array_length(w.evidence_json), COALESCE(json_extract(w.options_json, '$.language'), ''),
		w.range_start, w.range_end, COALESCE(r.skip_reason, ''), w.selected_topic_number, w.options_json, COALESCE(w.range_source_turn_id, ''),
		COALESCE(t.mode, ''), w.model_id, w.model_name, w.reasoning_effort, w.model_connection, w.step_models_json, w.project_title
		FROM workflow_runs w LEFT JOIN workflow_requests r ON r.project_id = w.project_id AND r.request_id = w.skipped_request_id
		LEFT JOIN turns t ON t.turn_id = w.range_source_turn_id
		WHERE w.project_id = ? AND (? = '' OR w.run_id = ?) ORDER BY w.ordinal DESC LIMIT 1`, projectID, runID, runID).
		Scan(&run.RunID, &run.WorkflowKey, &run.Revision, &run.Status, &run.templateCheckpoints, &run.CreatedAt, &run.step,
			&run.TargetPaperCount, &run.SourceCount, &run.Language, &run.rangeStart, &run.rangeEnd, &skipReason, &run.selectedTopic,
			&run.optionsJSON, &run.rangeSourceTurnID, &mode, &run.modelID, &run.Model, &run.ReasoningEffort, &run.modelConnection, &stepModelsJSON, &run.ProjectTitle)
	if err != nil {
		return WorkflowRun{}, err
	}
	run.Status = workflowRunStatus(run.Status)
	if err := json.Unmarshal([]byte(stepModelsJSON), &run.stepModels); err != nil {
		return WorkflowRun{}, err
	}
	run.ConfirmEachStep = mode == turnModeConfirmAll
	run.Checkpoints = workflowCheckpoints(run.templateCheckpoints, mode)
	cfg, err := parseWorkflowRunConfig(run.optionsJSON)
	if err != nil {
		return WorkflowRun{}, err
	}
	if err := run.readOptions(cfg); err != nil {
		return WorkflowRun{}, err
	}
	stages := cfg.stages(run.WorkflowKey)
	last := run.rangeEnd
	if last == workflowThroughLast {
		last = len(stages) - 1
	}
	if run.rangeStart < 0 || last < run.rangeStart || last >= len(stages) {
		return WorkflowRun{}, errors.New("stored workflow range is invalid")
	}
	if run.step < 0 || run.step >= len(stages) {
		return WorkflowRun{}, errors.New("stored workflow cursor is invalid")
	}
	run.Scope = WorkflowScope{StartStep: stages[run.rangeStart].key, EndStep: stages[last].key}
	run.Steps = make([]WorkflowStep, len(stages))
	for i, stage := range stages {
		model := run.stepModels[stage.key]
		run.Steps[i] = WorkflowStep{projectTemplateStep: stage.describe(run.WorkflowKey), Status: "PENDING", Model: model.Model, ReasoningEffort: model.ReasoningEffort}
	}
	if err := run.readStepAttempts(ctx, tx, stages); err != nil {
		return WorkflowRun{}, err
	}
	if skipReason != "" {
		step := &run.Steps[run.step]
		step.Status, step.Message = workflowStepSkipped, skipReason
	}
	for i := range run.Steps {
		if (run.Steps[i].Status == "PENDING" || run.Steps[i].Status == workflowStepStale) &&
			slices.Contains(run.SkippedSteps, run.Steps[i].Key) &&
			(run.Status == workflowDone || i < run.step) {
			run.Steps[i].Status, run.Steps[i].Message = workflowStepSkipped, "启动时已设为跳过"
		}
	}
	for i := range run.Steps {
		run.Steps[i].Rerunnable = workflowRerunEligibility(run, stages, i) == nil
	}
	run.AcceptStepKey = acceptableWorkflowStep(run, stages)
	run.SkipStepKey = skippableWorkflowStep(run, stages)
	return run, nil
}

func (run *WorkflowRun) readOptions(runCfg workflowRunConfig) error {
	var settings any
	switch {
	case run.Status == workflowImported:
		// Archives carry artifacts, without the settings used to execute the run.
	case isProposalWorkflow(run.WorkflowKey):
		run.Proposal = new(proposalTargets)
		settings = run.Proposal
	case isCourseWorkflow(run.WorkflowKey):
		run.Course = new(courseSettings)
		settings = run.Course
	case isSoftwareRegistrationWorkflow(run.WorkflowKey):
		run.Software = new(softwareSettings)
		settings = run.Software
	case isPatentWorkflow(run.WorkflowKey):
		run.Patent = new(patentSettings)
		settings = run.Patent
	}
	if settings != nil {
		if err := json.Unmarshal([]byte(run.optionsJSON), settings); err != nil {
			return err
		}
	}
	run.SkippedSteps = runCfg.SkippedSteps
	run.StepOrder = runCfg.StepOrder
	run.MaxStepRetries = runCfg.MaxStepRetries
	run.EvidenceTasks = runCfg.EvidenceTasks
	run.networkTable = runCfg.networkTable
	if run.MaxStepRetries == 0 {
		run.MaxStepRetries = defaultMaxStepRetries
	}
	if run.WorkflowKey == mathModelingWorkflow {
		contestID := runCfg.ContestID
		if contestID == "" {
			contestID = defaultMathModelingContestID
		}
		if contest, ok := mathModelingContestFor(contestID); ok {
			run.Contest = &contest
			if run.Language == "" {
				run.Language = contest.Language
			}
		}
	}
	return nil
}

func (run *WorkflowRun) readStepAttempts(ctx context.Context, tx *sql.Tx, stages []workflowStage) error {
	rows, err := tx.QueryContext(ctx, `SELECT t.workflow_step, t.task_id, t.status, t.message, t.workflow_superseded, history.artifacts,
		COALESCE(v.version_id, ''), COALESCE(v.path, ''), COALESCE(v.sha256, ''), t.workflow_topic_data,
		CASE WHEN t.status = 'SUCCEEDED' THEN length(CAST(t.markdown AS BLOB)) ELSE 0 END
		FROM tasks t JOIN (
			SELECT MAX(ordinal) AS latest, COUNT(CASE WHEN status = 'SUCCEEDED' THEN 1 END) AS artifacts
			FROM tasks WHERE workflow_run_id = ? GROUP BY workflow_step
		) history ON t.ordinal = history.latest
		LEFT JOIN workspace_versions v ON v.version_id = t.workflow_source_version_id AND v.project_id = t.project_id`, run.RunID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var index, count int
		var size int64
		var superseded bool
		var id, status, message, topicData string
		var source workflowArtifactSource
		if err := rows.Scan(&index, &id, &status, &message, &superseded, &count,
			&source.VersionID, &source.Path, &source.SHA256, &topicData, &size); err != nil {
			return err
		}
		if index < 0 || index >= len(run.Steps) {
			return errors.New("stored workflow task step is invalid")
		}
		step := &run.Steps[index]
		step.ArtifactCount = count
		if superseded {
			if count > 0 {
				step.Status = workflowStepStale
			}
			continue
		}
		if index == run.step {
			run.stepTaskID = id
		}
		step.TaskID, step.Status, step.Message = id, status, message
		if status == taskSucceeded {
			step.ArtifactID = id
			step.ArtifactName = workflowArtifactFilename(run.WorkflowKey, stages[index])
			step.ArtifactSize = &size
			step.NetworkResults = run.WorkflowKey == networkPaperWorkflow && step.Key == "baseline" && topicData != ""
			if source.VersionID != "" {
				step.Source = &source
			}
			if run.Status != workflowImported && run.WorkflowKey == topicWorkflow && index == topicShortlistStep {
				var choice topicChoice
				if err := json.Unmarshal([]byte(topicData), &choice); err != nil {
					return err
				}
				choice.SelectedNumber = run.selectedTopic
				run.TopicChoice = &choice
			}
		}
	}
	return rows.Err()
}

func (s *Store) applyWorkflow(ctx context.Context, projectID, action string, req workflowRequest, modelReady bool) (WorkflowRun, bool, error) {
	if action == workflowStart && req.NetworkVersionID != "" {
		if err := s.prepareNetworkLaunch(ctx, projectID, &req); err != nil {
			return WorkflowRun{}, false, err
		}
	}
	execReady := s.IsExecutorRoleConfigured(ctx, projectID, executor.RoleWorkflowExecute)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowRun{}, false, err
	}
	defer tx.Rollback()
	run, applied, err := applyWorkflowInTxWithExecutor(ctx, tx, projectID, action, req, modelReady || execReady, execReady)
	if err != nil || !applied {
		return run, false, err
	}
	return run, true, tx.Commit()
}

func applyWorkflowInTx(ctx context.Context, tx *sql.Tx, projectID, action string, req workflowRequest, modelReady bool) (WorkflowRun, bool, error) {
	return applyWorkflowInTxWithExecutor(ctx, tx, projectID, action, req, modelReady, false)
}
