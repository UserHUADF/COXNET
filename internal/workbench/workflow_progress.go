package workbench

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The checkpoint is also the project-level pause record for the HITL panel.
type workflowPauseNotice struct {
	reason, message string
}

type workflowProgress struct {
	key                string
	stages             []workflowStage
	step               int
	status, stepStatus string
	pausedByBudget     bool
	notice             *workflowPauseNotice
}

func (s *Store) finishWorkflowStep(ctx context.Context, tx *sql.Tx, projectID string, task Task, status string, repairExhausted bool) error {
	progress := workflowProgress{step: task.workflowStep, status: status, stepStatus: status}
	var mode, optionsJSON string
	var templateCheckpoints bool
	var end int
	// A non-successful attempt must also use the pinned order when reporting
	// its failed, interrupted or cancelled step to the project event feed.
	err := tx.QueryRowContext(ctx, `SELECT w.workflow_key, w.checkpoints, w.range_end, COALESCE(t.mode, ''), w.options_json
		FROM workflow_runs w LEFT JOIN turns t ON t.turn_id = w.range_source_turn_id
		WHERE w.project_id = ? AND w.run_id = ? AND w.step_no = ?`, projectID, task.workflowRunID, task.workflowStep).
		Scan(&progress.key, &templateCheckpoints, &end, &mode, &optionsJSON)
	if err != nil {
		return err
	}
	cfg, err := parseWorkflowRunConfig(optionsJSON)
	if err != nil {
		return err
	}
	progress.stages = cfg.stages(progress.key)
	if task.workflowStep < 0 || task.workflowStep >= len(progress.stages) {
		return errors.New("stored workflow task step is invalid")
	}
	hitl, err := s.projectHITLState(ctx, tx, projectID)
	if err != nil {
		return err
	}
	switch status {
	case workflowPaused:
		// Dispatch was denied by the budget. Retain this step for resumption.
		progress.stepStatus, progress.pausedByBudget = taskInterrupted, true
	case taskSucceeded:
		checkpoints := workflowCheckpoints(templateCheckpoints, mode)
		switch hitl.Mode {
		case HITLModeGateAuto:
			checkpoints = mode == turnModeConfirmAll
		case HITLModeStepByStep:
			checkpoints = true
		}
		if progress.key == topicWorkflow && task.workflowStep == topicShortlistStep && !checkpoints {
			choice, err := readTopicStep[topicChoice](ctx, tx, task.workflowRunID, task.workflowStep)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE workflow_runs SET selected_topic_number = ? WHERE run_id = ?`,
				choice.RecommendedNumber, task.workflowRunID); err != nil {
				return err
			}
		}
		confirmEach := hitl.Mode == HITLModeStepByStep || mode == turnModeConfirmAll
		progress.step, progress.status = advanceWorkflowStep(progress.key, progress.stages, cfg.SkippedSteps,
			task.workflowStep, end, checkpoints, confirmEach)
	}
	// Respect a manual stop, range end or explicit confirmation before
	// evaluating automatic gates. A repair failure pauses at the failed step.
	failedRepair := status == taskFailed && repairExhausted
	if hitl.Mode == HITLModeGateAuto && (failedRepair || progress.status == taskQueued) {
		if tripped, reason, message := s.EvaluateSmartPause(ctx, tx, projectID, failedRepair); tripped {
			progress.status = workflowPaused
			progress.notice = &workflowPauseNotice{reason: reason, message: message}
		}
	}
	if progress.status == taskQueued && progress.stages[progress.step].prompt != "" {
		if err := checkProjectModelRunBudget(ctx, tx, projectID); errors.Is(err, errModelRunBudgetExceeded) {
			progress.status, progress.pausedByBudget = workflowPaused, true
		} else if err != nil {
			return err
		}
	}
	if err := tx.QueryRowContext(ctx, `UPDATE workflow_runs SET
		status = CASE WHEN ? = 'CANCELLED' AND status = 'PAUSING' THEN 'PAUSED' ELSE ? END,
		step_no = ?, revision = revision + 1 WHERE run_id = ? RETURNING status`,
		progress.status, progress.status, progress.step, task.workflowRunID).Scan(&progress.status); err != nil {
		return err
	}
	if err := progress.recordEvents(ctx, tx, projectID, task); err != nil {
		return err
	}
	if progress.status == taskQueued {
		if err := enqueueWorkflowStep(ctx, tx, projectID, task.workflowRunID, progress.step, progress.stages[progress.step]); err != nil {
			return err
		}
	}
	return nil
}

func (p workflowProgress) recordEvents(ctx context.Context, tx *sql.Tx, projectID string, task Task) error {
	stepKey := p.stages[task.workflowStep].key
	if err := appendProjectEvent(ctx, tx, projectID, projectEventWorkflowStep, task.workflowRunID,
		fmt.Sprintf("工作流步骤 %s 状态更新为 %s", stepKey, p.stepStatus), map[string]any{
			"runId": task.workflowRunID, "workflowKey": p.key, "stepKey": stepKey, "stepIndex": task.workflowStep,
			"status": p.stepStatus, "workflowStatus": p.status,
		}); err != nil {
		return err
	}
	switch p.status {
	case workflowWaiting, workflowWaitingTopic, workflowRangeCompleted, workflowPaused:
	default:
		return nil
	}
	payload := map[string]any{
		"runId": task.workflowRunID, "workflowKey": p.key, "status": p.status, "nextStepKey": p.stages[p.step].key,
	}
	summary := fmt.Sprintf("工作流到达检查点或暂停（%s）", p.status)
	if p.notice != nil {
		payload["hitlMode"] = HITLModeGateAuto
		payload["reason"] = "SMART_PAUSE"
		payload["smartPauseReason"] = p.notice.reason
		summary = p.notice.message
	} else if p.pausedByBudget {
		payload["reason"] = "MODEL_RUN_BUDGET_EXCEEDED"
		summary = "工作流因项目模型运行次数达技术上限而暂停，调高上限后可继续原步骤"
	}
	return appendProjectEvent(ctx, tx, projectID, projectEventWorkflowCheckpoint, task.workflowRunID, summary, payload)
}

func recoverInterruptedWorkflows(tx *sql.Tx) error {
	rows, err := tx.Query(`UPDATE workflow_runs SET revision = revision + 1,
		status = CASE status WHEN 'PAUSING' THEN 'PAUSED' WHEN 'CANCELLING' THEN 'CANCELLED' ELSE 'INTERRUPTED' END
		WHERE status IN ('RUNNING', 'PAUSING', 'CANCELLING')
		RETURNING project_id, run_id, workflow_key, status`)
	if err != nil {
		return err
	}
	type interruptedWorkflow struct {
		projectID   string
		runID       string
		workflowKey string
		status      string
	}
	var recovered []interruptedWorkflow
	for rows.Next() {
		var item interruptedWorkflow
		if err := rows.Scan(&item.projectID, &item.runID, &item.workflowKey, &item.status); err != nil {
			_ = rows.Close()
			return err
		}
		recovered = append(recovered, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range recovered {
		if err := appendProjectEvent(context.Background(), tx, item.projectID, projectEventWorkflowStep, item.runID,
			fmt.Sprintf("服务重启导致工作流状态更新为 %s", item.status), map[string]any{
				"runId":          item.runID,
				"workflowKey":    item.workflowKey,
				"status":         item.status,
				"workflowStatus": item.status,
				"reason":         "server_restart",
			}); err != nil {
			return err
		}
	}
	return nil
}
