package workbench

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// A project archive retains successful outputs, not the live queue or its
// authorization. A step can have historical outputs and no current output.
type archiveWorkflow struct {
	key       string
	order     []string
	artifacts []projectArchiveArtifact
	stepIndex map[string]int
	latest    map[string]int
}

// Preview and import use the same mapping. Preserve the original order even
// if dependency rules for newly started workflows have since changed.
func organizeArchiveWorkflows(manifest projectArchiveManifest) ([]archiveWorkflow, error) {
	var runs []archiveWorkflow
	index := make(map[string]int)
	for _, artifact := range manifest.Artifacts {
		id := strings.TrimSpace(artifact.RunID)
		if id == "" {
			id = "archived-run"
		}
		i, ok := index[id]
		if !ok {
			i = len(runs)
			index[id] = i
			runs = append(runs, archiveWorkflow{order: manifest.StepOrders[id]})
		}
		runs[i].artifacts = append(runs[i].artifacts, artifact)
	}
	for id, order := range manifest.StepOrders {
		if _, exists := index[id]; !exists || len(order) == 0 {
			return nil, fmt.Errorf("%w: unknown or empty workflow order", errInvalidProjectArchive)
		}
	}
	for i := range runs {
		run := &runs[i]
		run.key = resolveArchiveArtifactWorkflow(run.artifacts)
		stages := stagesInOrder(run.key, run.order)
		if len(stages) == 0 {
			return nil, fmt.Errorf("%w: invalid workflow order", errInvalidProjectArchive)
		}
		run.stepIndex = make(map[string]int, len(stages))
		run.latest = make(map[string]int, len(stages))
		for j, stage := range stages {
			run.stepIndex[stage.key] = j
		}
		for j, a := range run.artifacts {
			if _, ok := run.stepIndex[a.StepKey]; !ok || (a.WorkflowKey != "" && a.WorkflowKey != run.key) {
				return nil, fmt.Errorf("%w: mismatched workflow artifact", errInvalidProjectArchive)
			}
			run.latest[a.StepKey] = j
		}
	}
	return runs, nil
}

func (s *Store) restoreArchivedWorkflows(ctx context.Context, tx *sql.Tx, projectID, now string, parsed *parsedProjectArchive) error {
	createdAt := func(value string) string {
		if _, err := time.Parse(createdAtLayout, value); err != nil {
			return now
		}
		return value
	}
	for _, run := range parsed.workflows {
		runID := rand.Text()
		options, err := json.Marshal(workflowRunConfig{StepOrder: run.order})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_runs
			(run_id, project_id, workflow_key, status, revision, checkpoints, created_at, project_title, options_json)
			VALUES (?, ?, ?, ?, 1, 0, ?, ?, ?)`, runID, projectID, run.key, workflowImported,
			createdAt(run.artifacts[0].CreatedAt), parsed.manifest.Project.Title, string(options)); err != nil {
			return err
		}
		for i, a := range run.artifacts {
			var networkData string
			if a.NetworkResult != nil {
				networkData = parsed.networkResults[a.NetworkResult.SHA256]
				if run.key != networkPaperWorkflow || networkData == "" {
					return errInvalidProjectArchive
				}
			}
			raw, err := s.readObject(a.SHA256)
			if err != nil {
				return err
			}
			// Legacy archives omitted the flag and used the last version per step.
			superseded := a.Superseded || i != run.latest[a.StepKey]
			if _, err := tx.ExecContext(ctx, `INSERT INTO tasks
				(project_id, task_id, instruction, revision, status, created_at, workflow_run_id, workflow_step,
				 markdown, inputs_json, workflow_topic_data, workflow_superseded)
				VALUES (?, ?, ?, 1, 'SUCCEEDED', ?, ?, ?, ?, '[]', ?, ?)`, projectID, rand.Text(), a.StepKey,
				createdAt(a.CreatedAt), runID, run.stepIndex[a.StepKey], string(raw), networkData, superseded); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolveArchiveArtifactWorkflow(artifacts []projectArchiveArtifact) string {
	for _, a := range artifacts {
		if a.WorkflowKey != "" {
			if _, ok := workflowStages[a.WorkflowKey]; ok {
				return a.WorkflowKey
			}
		}
	}
	// Match by artifact filename and step key against known workflow definitions.
	bestKey := ""
	bestMatches := 0
	for wfKey, stages := range workflowStages {
		matches := 0
		for _, a := range artifacts {
			for _, st := range stages {
				if st.key == a.StepKey && workflowArtifactFilename(wfKey, st) == a.Name {
					matches++
					break
				}
			}
		}
		if matches > bestMatches || (matches == bestMatches && matches > 0 && wfKey > bestKey) {
			bestMatches = matches
			bestKey = wfKey
		}
	}
	if bestKey != "" {
		return bestKey
	}
	return experimentWorkflow
}
