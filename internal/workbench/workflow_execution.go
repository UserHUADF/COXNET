package workbench

import (
	"context"
	"encoding/json"
	"strings"

	"research-agent/internal/inference"
)

// A worker binds a task to one immutable run and position. Family-specific
// generators consume the same plan and evidence as scheduling and preview.
type workflowExecution struct {
	project           Project
	task              Task
	key               string
	options, evidence string
	cfg               workflowRunConfig
	sources           []reviewSource
	stages            []workflowStage
	stage             workflowStage
	selectedTopic     int
	model             *inference.Client
	input             string
}

func (s *Store) prepareWorkflowExecution(ctx context.Context, model *inference.Client, project Project, task Task, execReady bool) (*workflowExecution, error) {
	w := &workflowExecution{project: project, task: task}
	var sourceTurnID, modelName, reasoningEffort, connection, overrides string
	if err := s.db.QueryRowContext(ctx, `SELECT workflow_key, evidence_json, options_json, selected_topic_number,
		COALESCE(range_source_turn_id, ''), model_name, reasoning_effort, model_connection, step_models_json, project_title
		FROM workflow_runs WHERE project_id = ? AND run_id = ? AND step_no = ?`,
		project.ProjectID, task.workflowRunID, task.workflowStep).Scan(&w.key, &w.evidence, &w.options, &w.selectedTopic,
		&sourceTurnID, &modelName, &reasoningEffort, &connection, &overrides, &w.project.Title); err != nil {
		return nil, err
	}
	cfg, err := parseWorkflowRunConfig(w.options)
	if err != nil {
		return nil, err
	}
	w.cfg = cfg
	w.stages = cfg.stages(w.key)
	if task.workflowStep < 0 || task.workflowStep >= len(w.stages) {
		return nil, errWorkflowStep
	}
	w.stage = w.stages[task.workflowStep]
	if !hasOrderedDependencies(w.stages, task.workflowStep) {
		return nil, errWorkflowHistoricalOrder
	}
	if workflowUsesLiterature(w.key) {
		if err := json.Unmarshal([]byte(w.evidence), &w.sources); err != nil {
			return nil, err
		}
	}
	if w.stage.prompt == "" {
		// Local work must not depend on a model profile, an unrelated
		// conversation attachment, or provider-specific prompt preparation.
		return w, nil
	}
	if scope := execScopeFromContext(ctx); scope != nil {
		scope.stepKey = w.stage.key
		if language := strings.TrimSpace(cfg.Language); language != "" {
			scope.language = language
		}
	}
	w.model = model
	if !execReady {
		if model == nil {
			return nil, errModelUnavailable
		}
		var stepModels workflowStepModels
		if err := json.Unmarshal([]byte(overrides), &stepModels); err != nil {
			return nil, err
		}
		if selected, ok := stepModels[w.stage.key]; ok {
			modelName, reasoningEffort = selected.Model, selected.ReasoningEffort
		}
		if modelName != "" {
			if connection != model.ConnectionFingerprint() {
				return nil, workflowOutputError{errWorkflowModelConnection}
			}
			w.model = model.ForModel(modelName, reasoningEffort)
		}
	}
	w.input = researchTaskInput(w.project, task.Instruction)
	if sourceTurnID != "" {
		source, err := s.taskTurnContext(ctx, project.ProjectID, sourceTurnID)
		if err != nil {
			return nil, err
		}
		w.input += source
	}
	w.input += cfg.evidenceContext()
	return w, nil
}

func (w *workflowExecution) literatureContext() string {
	input := "\n\n本轮固定的文献元数据（JSON）\n" + w.evidence
	if len(w.sources) == 0 {
		input += "\n本轮暂无已核验来源。请标注证据缺口，缺少文献的地方写「待补」。不要生成引用键或占位引用。"
	}
	return input
}

func (s *Store) generateWorkflowResult(ctx context.Context, model *inference.Client, project Project, task Task, execReady bool) (taskResult, error) {
	w, err := s.prepareWorkflowExecution(ctx, model, project, task, execReady)
	if err != nil {
		return taskResult{}, err
	}
	switch {
	case w.key == topicWorkflow:
		return s.generateTopicStep(ctx, w)
	case isCourseWorkflow(w.key):
		return s.generateCourseStep(ctx, w)
	case isSoftwareRegistrationWorkflow(w.key):
		return s.generateSoftwareRegistrationStep(ctx, w)
	case isPatentWorkflow(w.key):
		return s.generatePatentStep(ctx, w)
	case w.key == networkPaperWorkflow:
		return s.generateNetworkPaperStep(ctx, w)
	case isExpandedWorkflow(w.key):
		return s.generateExpandedWorkflowStep(ctx, w)
	default:
		return s.generateWritingStep(ctx, w)
	}
}
