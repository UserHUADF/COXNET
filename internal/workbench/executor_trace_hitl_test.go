package workbench

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"research-agent/internal/executor"
)

func TestWorkflowHITLLegacyAcknowledgementAndEventOrder(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	legacy := store.projectHITLFilePath(id)
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	// An old checkpoint can have been acknowledged after the pause was emitted.
	if err := appendProjectEvent(ctx, store.db, id, projectEventWorkflowCheckpoint, "old", "old pause",
		map[string]any{"reason": "SMART_PAUSE", "smartPauseReason": SmartPauseClaimRefuted}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte(`{"mode":"step-by-step","smartPaused":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetProjectHITLState(ctx, id); err != nil || got.Mode != HITLModeStepByStep || got.SmartPaused {
		t.Fatalf("legacy mode was not honored: %+v (%v)", got, err)
	}
	want, err := store.SaveProjectHITLMode(ctx, id, HITLModeGateAuto)
	if err != nil || want.UpdatedAt == "" {
		t.Fatalf("save mode: %+v (%v)", want, err)
	}
	if err := appendProjectEvent(ctx, store.db, id, projectEventWorkflowCheckpoint, "new", "ordinary checkpoint",
		map[string]any{"status": workflowWaiting}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetProjectHITLState(ctx, id); err != nil || got != want {
		t.Fatalf("legacy mode or unrelated checkpoint shadowed the newer event: %+v (%v)", got, err)
	}
	if _, err := store.SaveProjectHITLMode(ctx, "missing", HITLModeGateAuto); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("saving a mode on a missing project: %v", err)
	}
	if _, err := store.GetProjectHITLState(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("reading a mode on a missing project: %v", err)
	}
}

func TestWorkflowHITLCheckpointSurvivesWorkspaceRestore(t *testing.T) {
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
	if err := store.finishTask(ctx, id, task, taskFailed, "failed", taskResult{repairExhausted: true}); err != nil {
		t.Fatal(err)
	}
	want, err := store.GetProjectHITLState(ctx, id)
	if err != nil || !want.SmartPaused || want.SmartPauseReason != SmartPauseRepairExhausted || want.SmartPauseMessage == "" {
		t.Fatalf("missing pause: %+v (%v)", want, err)
	}
	var buf bytes.Buffer
	if err := store.writeWorkspaceBackup(ctx, t.TempDir(), &buf); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "restored")
	if err := RestoreWorkspace(ctx, archive, dest); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if got, err := restored.GetProjectHITLState(ctx, id); err != nil || got != want {
		t.Fatalf("restored pause: %+v (%v), want %+v", got, err, want)
	}
	cleared, err := restored.SaveProjectHITLMode(ctx, id, HITLModeGateAuto)
	if err != nil || cleared.SmartPaused || cleared.SmartPauseMessage != "" || cleared.SmartPauseReason != "" {
		t.Fatalf("failed to acknowledge pause: %+v (%v)", cleared, err)
	}
	if got, err := restored.GetProjectHITLState(ctx, id); err != nil || got != cleared {
		t.Fatalf("acknowledgement not visible: %+v (%v)", got, err)
	}
	if run, err := restored.latestWorkflow(ctx, id); err != nil || run.Status != workflowPaused {
		t.Fatalf("acknowledgement must not dispatch a task: %+v (%v)", run, err)
	}
}

func TestGateAutoWorkflowBoundaries(t *testing.T) {
	ctx := t.Context()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const refuted = "| C1 | 主张 | 实验 | 指标 | 边界 | 图一 | REFUTED |\n"
	const example = "| C1 | 主张 | 实验 | 指标 | 可证伪条件 | 图一 | 已证 |\n~~~md\n" + refuted + "~~~\n"
	for _, tc := range []struct {
		name, ledger, throughStep string
		used, limit               int
		status, reason            string
	}{
		{"below-limit", example, "", 8, 10, taskQueued, ""},
		{"at-threshold", "", "", 9, 10, workflowPaused, SmartPauseBudgetThreshold},
		{"unlimited", "", "", 10, 0, taskQueued, ""},
		{"refuted", refuted, "", 0, 0, workflowPaused, SmartPauseClaimRefuted},
		{"range-end", refuted, "scope", 0, 0, workflowRangeCompleted, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _, err := store.createProject(ctx, createProjectInput{
				RequestID: tc.name, Title: tc.name, TemplateID: "experiment",
			})
			if err != nil {
				t.Fatal(err)
			}
			id := project.ProjectID
			if _, err := store.SaveProjectHITLMode(ctx, id, HITLModeGateAuto); err != nil {
				t.Fatal(err)
			}
			if tc.ledger != "" {
				if _, err := store.saveWorkspaceDocument(ctx, id, claimLedgerPath, "", tc.ledger); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := store.db.ExecContext(ctx, "UPDATE projects SET model_runs_used = ?, max_model_runs = ? WHERE project_id = ?", tc.used, tc.limit, id); err != nil {
				t.Fatal(err)
			}
			if _, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{RequestID: "start", ThroughStep: tc.throughStep}, true); err != nil {
				t.Fatal(err)
			}
			task, err := store.claimQueuedTask(ctx, id, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.finishTask(ctx, id, task, taskSucceeded, "", taskResult{markdown: "# Scope"}); err != nil {
				t.Fatal(err)
			}
			run, err := store.latestWorkflow(ctx, id)
			if err != nil || run.Status != tc.status || run.step != 1 {
				t.Fatalf("after scope: status=%s step=%d err=%v, want %s at step 1", run.Status, run.step, err, tc.status)
			}
			state, err := store.GetProjectHITLState(ctx, id)
			if err != nil || state.SmartPauseReason != tc.reason || state.SmartPaused != (tc.reason != "") {
				t.Fatalf("pause=%+v err=%v, want reason %q", state, err, tc.reason)
			}
		})
	}
}

func TestGateAutoRespectsExplicitTopicConfirmation(t *testing.T) {
	ctx := t.Context()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, _, err := store.createProject(ctx, createProjectInput{RequestID: "topic", Title: "选题", TemplateID: "topic"})
	if err != nil {
		t.Fatal(err)
	}
	id := project.ProjectID
	if _, err := store.SaveProjectHITLMode(ctx, id, HITLModeGateAuto); err != nil {
		t.Fatal(err)
	}
	turn, _, _, err := store.beginTurnWithExecutor(ctx, id, sendTurnInput{
		RequestID: "turn", Text: "逐步确认选题", Mode: turnModeConfirmAll,
	}, nil, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{RequestID: "start", sourceTurnID: turn.TurnID}, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= topicShortlistStep; i++ {
		task, err := store.claimQueuedTask(ctx, id, true)
		if err != nil {
			t.Fatal(err)
		}
		result := taskResult{markdown: "# Step"}
		if i == topicShortlistStep {
			result.topicData = `{"recommendedNumber":1,"candidates":[{"number":1},{"number":2}]}`
		}
		if err := store.finishTask(ctx, id, task, taskSucceeded, "", result); err != nil {
			t.Fatal(err)
		}
		run, err := store.latestWorkflow(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if i == topicShortlistStep {
			if run.Status != workflowWaitingTopic || run.selectedTopic != 0 {
				t.Fatalf("expected manual topic choice, got %s, selected %d", run.Status, run.selectedTopic)
			}
			return
		}
		if run.Status != workflowWaiting {
			t.Fatalf("step %d didn't wait for confirmation: %s", i, run.Status)
		}
		if _, _, err := store.applyWorkflow(ctx, id, workflowContinue, workflowRequest{
			RequestID: task.TaskID, RunID: run.RunID, ExpectedRevision: run.Revision,
		}, true); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLongTaskTrace(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.BeginTaskTrace("project", "task", "claude-cli", "revision")
	for i := 1; i <= 505; i++ {
		if i == 501 {
			store.BeginTaskTrace("project", "task", "codex-cli", "blind_review")
		}
		store.AppendTaskTrace("project", "task", executor.ExecEvent{Kind: executor.EventUsageDone, TurnNumber: i})
	}
	active, events := store.ReadTaskTraceSnapshot("project", "task")
	if !active || len(events) != 500 || events[0].Seq != 6 || events[499].Seq != 505 {
		t.Errorf("expected a rolling snapshot of events 6–505, active=%v count=%d", active, len(events))
	}
	store.EndTaskTrace("project", "task")
	store.AppendTaskTrace("project", "task", executor.ExecEvent{Kind: executor.EventUsageDone, TurnNumber: 506})
	active, events = store.ReadTaskTraceSnapshot("project", "task")
	if active || len(events) != 505 {
		t.Fatalf("expected complete history, active=%v count=%d", active, len(events))
	}
	if recent := store.traceHistory(t.Context(), "project", "task", true); len(recent) != 500 || recent[0].Seq != 6 || recent[499].Seq != 505 {
		t.Fatalf("interactive history must match the last 500 live events, got %d", len(recent))
	}
	if events[499].Engine != "claude-cli" || events[499].Role != "revision" || events[500].Engine != "codex-cli" || events[500].Role != "blind_review" {
		t.Errorf("wrong engine or role across calls: %+v", events[499:501])
	}
	for i, event := range events {
		if event.Seq != i+1 || event.Event.TurnNumber != event.Seq {
			t.Fatalf("event %d: %+v", i+1, event)
		}
	}
}
