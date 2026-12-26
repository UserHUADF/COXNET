package workbench

import (
	"testing"

	"research-agent/internal/executor"
)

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
	store.BeginTaskTrace("project", "task", "engine", "role")
	for i := 1; i <= 505; i++ {
		if i == 501 {
			store.BeginTaskTrace("project", "task", "second-engine", "second-role")
		}
		store.AppendTaskTrace("project", "task", executor.ExecEvent{TurnNumber: i})
	}
	active, events := store.ReadTaskTraceSnapshot("project", "task")
	if !active || len(events) != 500 || events[0].Seq != 6 || events[499].Seq != 505 {
		t.Errorf("expected a rolling snapshot of events 6–505, active=%v count=%d", active, len(events))
	}
	store.EndTaskTrace("project", "task")
	store.AppendTaskTrace("project", "task", executor.ExecEvent{TurnNumber: 506})
	active, events = store.ReadTaskTraceSnapshot("project", "task")
	if active || len(events) != 505 {
		t.Fatalf("expected complete history, active=%v count=%d", active, len(events))
	}
	if events[499].Engine != "engine" || events[499].Role != "role" || events[500].Engine != "second-engine" || events[500].Role != "second-role" {
		t.Errorf("wrong engine or role across calls: %+v", events[499:501])
	}
	for i, event := range events {
		if event.Seq != i+1 || event.Event.TurnNumber != event.Seq {
			t.Fatalf("event %d: %+v", i+1, event)
		}
	}
}
