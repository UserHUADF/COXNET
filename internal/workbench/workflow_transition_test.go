package workbench

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
)

func transitionFixture(t *testing.T, template string) (*Store, string) {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	project, _, err := store.createProject(t.Context(), createProjectInput{
		RequestID: "project", Title: "Workflow transitions", TemplateID: template,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, project.ProjectID
}

func TestWorkflowLeadingSkipAndEmptyRange(t *testing.T) {
	for _, end := range []string{"", "checklist", "scope"} {
		t.Run("through-"+end, func(t *testing.T) {
			ctx := t.Context()
			store, id := transitionFixture(t, "experiment")
			start := workflowRequest{
				RequestID: "start", ThroughStep: end,
				StepOrder: []string{"checklist", "scope", "plan"}, SkippedSteps: []string{"checklist"},
			}
			run, applied, err := store.applyWorkflow(ctx, id, workflowStart, start, true)
			if err != nil || !applied || run.step != 1 || run.Steps[0].Status != workflowStepSkipped {
				t.Fatalf("first enabled step should be scope: %+v (%v)", run, err)
			}
			if end == "checklist" {
				if run.Status != workflowRangeCompleted || run.Steps[1].Status != "PENDING" || run.Scope.EndStep != end {
					t.Fatalf("skipping the entire requested range must stop before scope: %+v", run)
				}
				if _, err := store.claimQueuedTask(ctx, id, true); !errors.Is(err, sql.ErrNoRows) {
					t.Fatalf("empty range queued a task: %v", err)
				}
				run, _, err = store.applyWorkflow(ctx, id, workflowContinue, workflowRequest{
					RequestID: "continue", RunID: run.RunID, ExpectedRevision: run.Revision,
				}, true)
				if err != nil {
					t.Fatal(err)
				}
			}
			if run.Status != taskQueued || run.Steps[1].Status != taskQueued {
				t.Fatalf("scope should be queued: %+v", run)
			}
			replayed, applied, err := store.applyWorkflow(ctx, id, workflowStart, start, false)
			if err != nil || applied || replayed.Revision != run.Revision {
				t.Fatalf("replay: %+v applied=%v err=%v", replayed, applied, err)
			}
			task, err := store.claimQueuedTask(ctx, id, true)
			if err != nil || task.workflowStep != 1 {
				t.Fatalf("expected only the scope task, got %+v (%v)", task, err)
			}
			if err := store.finishTask(ctx, id, task, taskSucceeded, "", taskResult{markdown: "# Scope"}); err != nil {
				t.Fatal(err)
			}
			after, err := store.latestWorkflow(ctx, id)
			if err != nil || after.Steps[0].TaskID != "" || after.Steps[1].Status != taskSucceeded ||
				(after.Status == workflowRangeCompleted) != (end == "scope") {
				t.Fatalf("range advanced incorrectly: %+v (%v)", after, err)
			}
		})
	}
}

func TestWorkflowSmartPauseEnforcesRetryBudgetAndReportsActualStep(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	if _, err := store.SaveProjectHITLMode(ctx, id, HITLModeGateAuto); err != nil {
		t.Fatal(err)
	}
	_, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{
		RequestID: "start", MaxStepRetries: 1, StepOrder: []string{"checklist", "scope", "plan"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, requestID := range []string{"retry", "over-limit"} {
		task, err := store.claimQueuedTask(ctx, id, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.finishTask(ctx, id, task, taskFailed, "invalid output", taskResult{repairExhausted: true}); err != nil {
			t.Fatal(err)
		}
		run, err := store.latestWorkflow(ctx, id)
		if err != nil || run.Status != workflowPaused || run.Steps[0].Status != taskFailed {
			t.Fatalf("smart pause lost the failure: %+v (%v)", run, err)
		}
		var stepKey, nextKey string
		if err := store.db.QueryRowContext(ctx, `SELECT
			(SELECT json_extract(payload_json, '$.stepKey') FROM project_events WHERE entity_id = ? AND kind = ? ORDER BY seq DESC LIMIT 1),
			(SELECT json_extract(payload_json, '$.nextStepKey') FROM project_events WHERE entity_id = ? AND kind = ? ORDER BY seq DESC LIMIT 1)`,
			run.RunID, projectEventWorkflowStep, run.RunID, projectEventWorkflowCheckpoint).Scan(&stepKey, &nextKey); err != nil {
			t.Fatal(err)
		}
		if stepKey != "checklist" || nextKey != stepKey {
			t.Errorf("events ignored the pinned order: completed=%q next=%q", stepKey, nextKey)
		}
		_, applied, err := store.applyWorkflow(ctx, id, workflowContinue, workflowRequest{
			RequestID: requestID, RunID: run.RunID, ExpectedRevision: run.Revision,
		}, true)
		if requestID == "retry" {
			if !applied || err != nil {
				t.Fatalf("first retry failed: %v", err)
			}
		} else if applied || !errors.Is(err, errWorkflowRetryBudget) {
			t.Fatalf("smart pause bypassed the retry budget: applied=%v err=%v", applied, err)
		}
	}
	if _, err := store.claimQueuedTask(ctx, id, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("exhausted retry budget left queued work: %v", err)
	}
}

func TestWorkflowRollbackDoesNotPublishSmartPause(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	if _, err := store.SaveProjectHITLMode(ctx, id, HITLModeGateAuto); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{RequestID: "start"}, true); err != nil {
		t.Fatal(err)
	}
	task, err := store.claimQueuedTask(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `CREATE TRIGGER reject_pause BEFORE INSERT ON project_events
		WHEN NEW.kind = 'workflow.checkpoint' BEGIN SELECT RAISE(ABORT, 'checkpoint unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	err = store.finishTask(ctx, id, task, taskFailed, "test", taskResult{repairExhausted: true})
	if err == nil || !strings.Contains(err.Error(), "checkpoint unavailable") {
		t.Fatalf("fixture failed to roll back: %v", err)
	}
	run, err := store.latestWorkflow(ctx, id)
	if err != nil || run.Status != taskRunning || run.Steps[0].Status != taskRunning {
		t.Fatalf("failed write leaked state: %+v (%v)", run, err)
	}
	if state, err := store.GetProjectHITLState(ctx, id); err != nil || state.SmartPaused {
		t.Fatalf("uncommitted smart pause reached disk: %+v (%v)", state, err)
	}
}

func TestWorkflowReplayUsesPinnedMaterialAfterDeletion(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "software_registration")
	material, _, err := store.saveMaterial(ctx, id, "guide.md", strings.NewReader("# Original"))
	if err != nil {
		t.Fatal(err)
	}
	start := workflowRequest{RequestID: "start", Software: &softwareOptions{MaterialIDs: []string{material.MaterialID}}}
	original, _, err := store.applyWorkflow(ctx, id, workflowStart, start, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.deleteMaterial(ctx, id, material.MaterialID); err != nil {
		t.Fatal(err)
	}
	start.Software.Version = defaultSoftwareVersion
	start.Checkpoints = new(true)
	replayed, applied, err := store.applyWorkflow(ctx, id, workflowStart, start, false)
	if err != nil || applied || replayed.RunID != original.RunID || replayed.Revision != original.Revision ||
		replayed.Software.Materials[0].SHA256 != material.SHA256 {
		t.Fatalf("normalized start replay used live material metadata: %+v, applied=%v (%v)", replayed, applied, err)
	}
	start.Software.MaterialIDs = []string{"another-missing-material"}
	if _, applied, err = store.applyWorkflow(ctx, id, workflowStart, start, true); applied || !errors.Is(err, errRequestConflict) {
		t.Fatalf("different pinned input accepted: applied=%v err=%v", applied, err)
	}
}

func TestWorkflowRejectsCorruptStepIndices(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{RequestID: "start"}, true); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{
		"UPDATE workflow_runs SET step_no = -1",
		"UPDATE workflow_runs SET step_no = 3",
		"UPDATE workflow_runs SET step_no = 0; UPDATE tasks SET workflow_step = -1",
		"UPDATE tasks SET workflow_step = 3",
	} {
		if _, err := store.db.ExecContext(ctx, change); err != nil {
			t.Fatal(err)
		}
		if _, err := store.latestWorkflow(ctx, id); err == nil {
			t.Fatalf("accepted corrupt cursor after %q", change)
		}
	}
}

func TestWorkflowReplayDoesNotReparsePinnedEdgeList(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "complex_network")
	file, err := store.saveWorkspaceDocument(ctx, id, "graph.csv", "", "s,t\na,b\nb,c")
	if err != nil {
		t.Fatal(err)
	}
	req := workflowRequest{RequestID: "start", NetworkVersionID: file.VersionID, NetworkDirected: true}
	run, _, err := store.applyWorkflow(ctx, id, workflowStart, req, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.materialObject(file.SHA256)); err != nil {
		t.Fatal(err)
	}
	replayed, applied, err := store.applyWorkflow(ctx, id, workflowStart, req, false)
	if err != nil || applied || replayed.RunID != run.RunID || replayed.NetworkSHA256 != file.SHA256 {
		t.Fatalf("replay lost its frozen edge list: %+v (%v)", replayed, err)
	}
	req.NetworkDirected = false
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, req, false); !errors.Is(err, errRequestConflict) {
		t.Fatalf("direction change escaped request conflict: %v", err)
	}
	req.RequestID = "new"
	var invalid networkInputError
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, req, true); !errors.As(err, &invalid) {
		t.Fatalf("new request must validate the edge list: %v", err)
	}
}

func TestWorkflowRestoresConfiguredSkipAfterUpstreamRerun(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{
		RequestID: "start", StepOrder: []string{"scope", "checklist", "plan"}, SkippedSteps: []string{"checklist"},
	}, true); err != nil {
		t.Fatal(err)
	}
	finish := func(want int) WorkflowRun {
		t.Helper()
		task, err := store.claimQueuedTask(ctx, id, true)
		if err != nil || task.workflowStep != want {
			t.Fatalf("expected step %d, got %+v (%v)", want, task, err)
		}
		if err := store.finishTask(ctx, id, task, taskSucceeded, "", taskResult{markdown: "# Result"}); err != nil {
			t.Fatal(err)
		}
		run, err := store.latestWorkflow(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	finish(0)
	current := finish(2)
	for i, key := range []string{"checklist", "scope"} {
		if _, _, err := store.applyWorkflow(ctx, id, workflowRerun, workflowRequest{
			RequestID: "rerun-" + key, RunID: current.RunID, ExpectedRevision: current.Revision, StepKey: key,
		}, true); err != nil {
			t.Fatal(err)
		}
		current = finish(1 - i)
	}
	if current.Status != workflowRangeCompleted || current.Steps[1].Status != workflowStepSkipped ||
		current.Steps[1].ArtifactCount != 1 || current.AcceptStepKey != "plan" || !current.Steps[2].Rerunnable {
		t.Fatalf("historical optional artifact blocked plan: %+v", current)
	}
}

func TestWorkflowCursorAndQueueStayAtomic(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	run, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{RequestID: "start"}, true)
	if err != nil {
		t.Fatal(err)
	}
	req := workflowRequest{RequestID: "stop", RunID: run.RunID, ExpectedRevision: run.Revision}
	if _, _, err := store.applyWorkflow(ctx, id, "unknown", req, true); !errors.Is(err, errWorkflowState) {
		t.Fatalf("unrecognized action changed run: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "UPDATE workflow_runs SET step_no = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.claimQueuedTask(ctx, id, true); !errors.Is(err, errTaskRevision) {
		t.Fatalf("claimed a stale queue row: %v", err)
	}
	if _, _, err := store.applyWorkflow(ctx, id, workflowPause, req, true); !errors.Is(err, errTaskRevision) {
		t.Fatalf("paused an unrelated step: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "UPDATE workflow_runs SET step_no = 0"); err != nil {
		t.Fatal(err)
	}
	paused, applied, err := store.applyWorkflow(ctx, id, workflowPause, req, true)
	if err != nil || !applied || paused.Status != workflowPaused || paused.Steps[0].Status != taskCancelled || paused.Revision != run.Revision+1 {
		t.Fatalf("rejected writes leaked a receipt or status: %+v (%v)", paused, err)
	}
}

func TestWorkflowReplayKeepsPreviouslyAcceptedOrder(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	start := workflowRequest{RequestID: "start"}
	original, _, err := store.applyWorkflow(ctx, id, workflowStart, start, true)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a receipt pinned before the current dependencies were enforced.
	if _, err := store.db.ExecContext(ctx, `UPDATE workflow_runs SET options_json = '{"stepOrder":["plan","scope","checklist"]}'`); err != nil {
		t.Fatal(err)
	}
	start.StepOrder = []string{"plan", "scope", "checklist"}
	replayed, applied, err := store.applyWorkflow(ctx, id, workflowStart, start, false)
	if err != nil || applied || replayed.RunID != original.RunID || replayed.Steps[0].Key != "plan" {
		t.Fatalf("replay tried to validate or overwrite historical order: %+v (%v)", replayed, err)
	}
	start.StepOrder = []string{"scope", "plan", "checklist"}
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, start, false); !errors.Is(err, errRequestConflict) {
		t.Fatalf("replay accepted changed order: %v", err)
	}
}
