package workbench

import (
	"context"
	"database/sql"
	"errors"
)

// The planner reads the latest run, remaining budget and current literature
// counts together. The command transaction still pins inputs independently.
type workflowSnapshot struct {
	templateID          string
	Run                 *WorkflowRun `json:"run"`
	MaxModelRuns        int          `json:"maxModelRuns"`
	ModelRunsUsed       *int         `json:"modelRunsUsed,omitempty"`
	VerifiedSourceCount *int         `json:"verifiedSourceCount,omitempty"`
}

func (s *Store) workflowSnapshot(ctx context.Context, projectID string) (workflowSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return workflowSnapshot{}, err
	}
	defer tx.Rollback()
	var result workflowSnapshot
	var used int
	if err := tx.QueryRowContext(ctx, `SELECT template_id, max_model_runs, model_runs_used
		FROM projects WHERE project_id = ?`, projectID).Scan(&result.templateID, &result.MaxModelRuns, &used); err != nil {
		return workflowSnapshot{}, err
	}
	// Unlimited projects have no remaining allowance to display. Unrelated chat
	// and edit calls must not change their workflow snapshots.
	if result.MaxModelRuns > 0 {
		result.ModelRunsUsed = &used
	}
	if workflowUsesLiterature(projectWorkflowKey(result.templateID)) {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM literature_citations
			WHERE project_id = ?`, projectID).Scan(&count); err != nil {
			return workflowSnapshot{}, err
		}
		result.VerifiedSourceCount = &count
	}
	run, err := readWorkflow(ctx, tx, projectID, "")
	if err == nil {
		result.Run = &run
	} else if !errors.Is(err, sql.ErrNoRows) {
		return workflowSnapshot{}, err
	}
	return result, nil
}
