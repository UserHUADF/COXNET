package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"research-agent/internal/inference"
)

func (s *Store) workflowContext(ctx context.Context, task Task, stages []workflowStage, first int) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workflow_step, markdown FROM tasks
		WHERE workflow_run_id = ? AND workflow_step >= ? AND workflow_step < ?
		AND status = 'SUCCEEDED' AND workflow_superseded = 0
		ORDER BY workflow_step`, task.workflowRunID, first, task.workflowStep)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var previous strings.Builder
	for rows.Next() {
		var stage int
		var markdown string
		if err := rows.Scan(&stage, &markdown); err != nil {
			return "", err
		}
		if stage < 0 || stage >= len(stages) {
			return "", errWorkflowStep
		}
		fmt.Fprintf(&previous, "\n\n--- %s ---\n%s", stages[stage].title, markdown)
	}
	return previous.String(), rows.Err()
}

type workflowOutputError struct{ err error }

func (e workflowOutputError) Error() string { return e.err.Error() }

func (s *Store) generateWritingStep(ctx context.Context, w *workflowExecution) (taskResult, error) {
	input := w.input
	first := 0
	usesLiterature := workflowUsesLiterature(w.key)
	if w.key == paperWorkflow {
		if w.stage.key == "structure" {
			_, manuscript, err := s.workflowArtifact(ctx, w.project.ProjectID, w.task.workflowRunID, "manuscript")
			if err != nil {
				return taskResult{}, err
			}
			return taskResult{markdown: paperCheck(manuscript)}, nil
		}
		input += "\n\n本轮写作设置（JSON）：\n" + w.options
	}
	if usesLiterature {
		if w.stage.key == "sources" {
			return taskResult{markdown: reviewSourcesMarkdown(w.sources)}, nil
		}
		input += w.literatureContext()
		if w.key != paperWorkflow {
			first = 1
		}
	}
	if isProposalWorkflow(w.key) {
		input += "\n\n本轮开题设置（JSON）：\n" + w.options
		if w.stage.key == "check" || (w.key == proposalWorkflow && w.stage.key != "sources" && w.stage.key != "outline") {
			var goals proposalTargets
			if err := json.Unmarshal([]byte(w.options), &goals); err != nil {
				return taskResult{}, err
			}
			if w.stage.key == "check" {
				return s.checkProposal(ctx, w.project.ProjectID, w.task.workflowRunID, goals, w.sources)
			}
			return s.sectionedProposalResult(ctx, w.model, w.project, w.task, w.stages, input, goals, w.sources)
		}
	}
	previous, err := s.workflowContext(ctx, w.task, w.stages, first)
	if err != nil {
		return taskResult{}, err
	}
	markdown, err := streamTaskMarkdown(ctx, w.model, w.stage.prompt, input+previous)
	if err == nil && usesLiterature {
		if invalid := checkWorkflowCitations(markdown, w.sources, w.key == reviewWorkflow); invalid != nil {
			return taskResult{}, workflowOutputError{invalid}
		}
	}
	return taskResult{markdown: markdown}, err
}

// ResumeQueuedTasks starts the persisted work that had not begun at shutdown.
func (s *Store) ResumeQueuedTasks(ctx context.Context, model *inference.Client) error {
	// Each worker resolves its own project overrides before claiming any tasks.
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT project_id FROM tasks WHERE status = 'QUEUED'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var projects []string
	for rows.Next() {
		var projectID string
		if err := rows.Scan(&projectID); err != nil {
			return err
		}
		projects = append(projects, projectID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, projectID := range projects {
		s.kickTaskQueue(projectID, model)
	}
	return nil
}
