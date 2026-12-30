package workbench

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type workflowLaunch struct {
	template, title string
	key, options    string
	target          int
}

// All workflow entry points (HTTP, project creation and conversation proposals)
// use the same receipt lookup, transition rules and atomic queue write.
func applyWorkflowInTxWithExecutor(ctx context.Context, tx *sql.Tx, projectID, action string, req workflowRequest, modelReady, execReady bool) (WorkflowRun, bool, error) {
	if run, replayed, err := replayWorkflowRequest(ctx, tx, projectID, action, req); err != nil || replayed {
		return run, false, err
	}
	var launch workflowLaunch
	if err := tx.QueryRowContext(ctx, `SELECT template_id, title FROM projects WHERE project_id = ?`, projectID).
		Scan(&launch.template, &launch.title); err != nil {
		return WorkflowRun{}, false, err
	}
	launch.key = projectWorkflowKey(launch.template)
	if launch.key == "" {
		return WorkflowRun{}, false, errWorkflowState
	}
	var err error
	launch.options, launch.target, err = workflowStartSettings(ctx, tx, projectID, launch.key, action, req)
	if err != nil {
		return WorkflowRun{}, false, err
	}
	current, err := readWorkflow(ctx, tx, projectID, "")
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return WorkflowRun{}, false, err
	}
	if action != workflowStart {
		launch.key, launch.options = current.WorkflowKey, current.optionsJSON
	}
	if req.workflowKey != "" && req.workflowKey != launch.key {
		return WorkflowRun{}, false, errWorkflowProposalStale
	}
	stages := workflowStagesForRun(launch.key, launch.options)
	next, err := planWorkflowTransition(current, stages, action, req)
	if err != nil {
		return WorkflowRun{}, false, err
	}
	if next.status == taskQueued {
		if err := prepareWorkflowSchedule(ctx, tx, projectID, action, req, current, stages, next, modelReady, execReady); err != nil {
			return WorkflowRun{}, false, err
		}
	}

	runID := current.RunID
	if action == workflowStart {
		runID = rand.Text()
		err = launch.insert(ctx, tx, projectID, runID, req, next)
	} else {
		err = updateWorkflowRun(ctx, tx, projectID, current, next)
	}
	if err != nil {
		return WorkflowRun{}, false, err
	}
	if next.status == taskQueued {
		if err := enqueueWorkflowStep(ctx, tx, projectID, runID, next.step, stages[next.step]); err != nil {
			return WorkflowRun{}, false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_requests
		(project_id, request_id, run_id, action, expected_revision, through_step, step_key, skip_reason, topic_number, requested_model_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, projectID, req.RequestID, runID, action, req.ExpectedRevision,
		req.ThroughStep, req.StepKey, req.Reason, req.CandidateNumber, req.ModelID); err != nil {
		return WorkflowRun{}, false, err
	}
	run, err := readWorkflow(ctx, tx, projectID, runID)
	if err != nil {
		return WorkflowRun{}, false, err
	}
	if err := recordWorkflowAction(ctx, tx, projectID, action, current.Status, req, run); err != nil {
		return WorkflowRun{}, false, err
	}
	return run, true, nil
}

func prepareWorkflowSchedule(ctx context.Context, tx *sql.Tx, projectID, action string, req workflowRequest, current WorkflowRun, stages []workflowStage, next workflowTransition, modelReady, execReady bool) error {
	// A failed task in gate-auto mode leaves its run PAUSED. Count the task
	// result, so that pausing cannot reset or bypass the step's retry limit.
	if action == workflowContinue && current.Steps[current.step].Status == taskFailed {
		var failures int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks
			WHERE workflow_run_id = ? AND workflow_step = ? AND workflow_superseded = 0 AND status = 'FAILED'`,
			current.RunID, current.step).Scan(&failures); err != nil {
			return err
		}
		if failures > current.MaxStepRetries {
			return errWorkflowRetryBudget
		}
	}
	skipped := current.SkippedSteps
	if action == workflowStart {
		skipped = req.SkippedSteps
	}
	if localWorkflowRange(stages, next.step, next.rangeEnd, skipped) {
		return nil
	}
	if !modelReady {
		return errModelUnavailable
	}
	if action != workflowStart && !execReady && current.modelConnection != "" && current.modelConnection != req.models.option(defaultModelID).connection {
		return errWorkflowModelConnection
	}
	if stages[next.step].prompt != "" {
		if err := checkProjectModelRunBudget(ctx, tx, projectID); err != nil {
			return err
		}
	}
	// An offline-only launch has no model identity yet. Bind it atomically
	// when the researcher first requests a range that needs a model.
	if action != workflowStart && !execReady && current.modelConnection == "" && current.Model == "" {
		model := req.models.option(current.modelID)
		if model.connection != "" {
			_, err := tx.ExecContext(ctx, `UPDATE workflow_runs SET model_name = ?, reasoning_effort = ?, model_connection = ?
				WHERE project_id = ? AND run_id = ? AND model_connection = '' AND model_name = ''`,
				model.Model, model.ReasoningEffort, model.connection, projectID, current.RunID)
			return err
		}
	}
	return nil
}

func (launch workflowLaunch) insert(ctx context.Context, tx *sql.Tx, projectID, runID string, req workflowRequest, next workflowTransition) error {
	modelID := req.ModelID
	if modelID == "" {
		modelID = req.models.defaultID(launch.template)
	}
	model := req.models.option(modelID)
	if modelID == alternateWorkflowModelID && model.Model == "" {
		return errWorkflowModelUnavailable
	}
	stepModels, err := freezeWorkflowStepModels(workflowStages[launch.key], req.StepModelIDs, req.models.options)
	if err != nil {
		return err
	}
	stepModelsJSON, err := json.Marshal(stepModels)
	if err != nil {
		return err
	}
	evidence, err := workflowLaunchEvidence(ctx, tx, projectID, launch.key, launch.target)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_runs
		(run_id, project_id, status, step_no, checkpoints, created_at, workflow_key, evidence_json, target_paper_count, options_json,
		 range_end, range_source_turn_id, model_id, model_name, reasoning_effort, model_connection, step_models_json, project_title)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?)`, runID, projectID, next.status, next.step,
		launchCheckpoints(launch.key, req), time.Now().UTC().Format(createdAtLayout), launch.key, evidence, launch.target, launch.options,
		next.rangeEnd, next.sourceTurnID, modelID, model.Model, model.ReasoningEffort, model.connection, string(stepModelsJSON), launch.title)
	return err
}

func workflowLaunchEvidence(ctx context.Context, tx *sql.Tx, projectID, key string, limit int) (string, error) {
	if !workflowUsesLiterature(key) {
		return "[]", nil
	}
	if limit == 0 {
		limit = defaultReviewTarget
	}
	sources, err := freezeLiteratureSources(ctx, tx, projectID, limit)
	if err != nil {
		return "", err
	}
	if key == reviewWorkflow && len(sources) == 0 {
		return "", errReviewSources
	}
	snapshot, err := json.Marshal(sources)
	return string(snapshot), err
}

func updateWorkflowRun(ctx context.Context, tx *sql.Tx, projectID string, current WorkflowRun, next workflowTransition) error {
	if next.stopTaskAs != "" {
		// Stop only the task associated with this cursor and state. A
		// mismatched worker must never be left running behind a paused run.
		var id string
		err := tx.QueryRowContext(ctx, `UPDATE tasks SET status = ?, revision = revision + 1
			WHERE project_id = ? AND task_id = ? AND workflow_run_id = ? AND workflow_step = ? AND status = ?
			RETURNING task_id`, next.stopTaskAs, projectID, current.stepTaskID, current.RunID, current.step, current.Status).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errTaskRevision
		}
		if err != nil {
			return err
		}
	}
	if next.supersede {
		// Preserve old artifacts for download, excluding them from dependencies.
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET workflow_superseded = 1
			WHERE workflow_run_id = ? AND workflow_step >= ? AND workflow_superseded = 0`, current.RunID, next.step); err != nil {
			return err
		}
	}
	var revision int
	err := tx.QueryRowContext(ctx, `UPDATE workflow_runs SET status = ?, revision = revision + 1,
		step_no = ?, range_start = ?, range_end = ?, skipped_request_id = NULLIF(?, ''), selected_topic_number = ?,
		range_source_turn_id = NULLIF(?, '') WHERE project_id = ? AND run_id = ? AND revision = ? RETURNING revision`,
		next.status, next.step, next.rangeStart, next.rangeEnd, next.skipRequestID, next.selectedTopic,
		next.sourceTurnID, projectID, current.RunID, current.Revision).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return errTaskRevision
	}
	return err
}

func enqueueWorkflowStep(ctx context.Context, tx *sql.Tx, projectID, runID string, step int, stage workflowStage) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO tasks(project_id, task_id, instruction, status, created_at, queued_seq, workflow_run_id, workflow_step)
		VALUES (?, ?, ?, 'QUEUED', ?, `+nextTaskQueuePosition+`, ?, ?)`,
		projectID, rand.Text(), stage.title, time.Now().UTC().Format(createdAtLayout), projectID, runID, step)
	return err
}

func recordWorkflowAction(ctx context.Context, tx *sql.Tx, projectID, action, prevStatus string, req workflowRequest, run WorkflowRun) error {
	eventKind := projectEventWorkflowStep
	eventSummary := fmt.Sprintf("工作流执行操作 %s（%s）", action, run.Status)
	eventPayload := map[string]any{
		"runId":       run.RunID,
		"workflowKey": run.WorkflowKey,
		"action":      action,
		"status":      run.Status,
		"revision":    run.Revision,
	}
	if req.StepKey != "" {
		eventPayload["stepKey"] = req.StepKey
	}
	switch action {
	case workflowPause:
		eventKind = projectEventWorkflowCheckpoint
		eventSummary = fmt.Sprintf("工作流已暂停（%s）", run.Status)
	case workflowContinue, workflowSelectTopic:
		if prevStatus == workflowWaiting || prevStatus == workflowWaitingTopic || prevStatus == workflowPaused || prevStatus == workflowRangeCompleted {
			eventKind = projectEventWorkflowCheckpoint
			eventPayload["fromStatus"] = prevStatus
			eventSummary = fmt.Sprintf("已确认工作流检查点继续（%s）", run.Status)
		}
	case workflowRerun:
		eventSummary = fmt.Sprintf("已发起重跑步骤 %s", req.StepKey)
	}
	return appendProjectEvent(ctx, tx, projectID, eventKind, run.RunID, eventSummary, eventPayload)
}
