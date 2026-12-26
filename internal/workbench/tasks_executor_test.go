package workbench

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"research-agent/internal/executor"
)

func TestQueuedTasksRespectProjectExecutorRoles(t *testing.T) {
	ctx := t.Context()
	store, handler := setupHermeticExecutorStore(t)
	project, _, err := store.createProject(ctx, createProjectInput{RequestID: "study", Title: "Study", TemplateID: "experiment"})
	if err != nil {
		t.Fatal(err)
	}
	id := project.ProjectID
	if _, err := store.db.ExecContext(ctx, "UPDATE executor_routing SET project_id = ?", id); err != nil {
		t.Fatal(err)
	}
	queue := func(name, kind string, inputs ...string) Task {
		t.Helper()
		task, _, err := store.applyTaskRequest(ctx, taskRequest{
			ProjectID: id, RequestID: name, Instruction: name, Action: proposeTask, Kind: kind, InputVersionIDs: inputs,
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		queued, _, err := store.applyTaskRequest(ctx, taskRequest{
			ProjectID: id, TaskID: task.TaskID, RequestID: "confirm-" + name, ExpectedRevision: task.Revision, Action: confirmTask,
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		return queued
	}
	check := func(task Task, want string) {
		t.Helper()
		got, err := lookupTask(ctx, store.db, id, task.TaskID)
		if err != nil || got.Status != want {
			t.Errorf("%s: got %s (%v), want %s", task.Instruction, got.Status, err, want)
		}
	}
	plan := queue("project-only", "")
	if err := store.ResumeQueuedTasks(ctx, nil); err != nil {
		t.Fatal(err)
	}
	store.tasks.wg.Wait()
	check(plan, taskSucceeded)

	// A missing executor leaves a previously accepted plan queued, without blocking local work.
	waiting := queue("waiting", "")
	if _, err := store.db.ExecContext(ctx, "DELETE FROM executor_routing WHERE role <> ?", executor.RoleConversation); err != nil {
		t.Fatal(err)
	}
	doc, err := store.saveWorkspaceDocument(ctx, id, "readings.csv", "", "baseline,variant\n1,2\n")
	if err != nil {
		t.Fatal(err)
	}
	local := queue("local", experimentComparisonTask, doc.VersionID)
	if err := store.ResumeQueuedTasks(ctx, nil); err != nil {
		t.Fatal(err)
	}
	store.tasks.wg.Wait()
	check(local, taskSucceeded)
	check(waiting, taskQueued)

	rec := doTestJSON(t, handler, http.MethodPut, "/api/v1/executor/routing", map[string]any{
		"projectId": id, "slots": []UpsertRoutingSlotInput{
			{Role: executor.RoleWorkflowExecute, Engine: executor.EngineMock, CCSwitchProfileID: "cl-main"},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	store.tasks.wg.Wait()
	check(waiting, taskSucceeded)
}

func TestConversationOnlyExecutor(t *testing.T) {
	ctx := t.Context()
	store, handler := setupHermeticExecutorStore(t)
	project, _, err := store.createProject(ctx, createProjectInput{RequestID: "study", Title: "Study", TemplateID: "experiment"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, "DELETE FROM executor_routing WHERE role <> ?", executor.RoleConversation); err != nil {
		t.Fatal(err)
	}
	rt, err := store.ExecutorRuntime()
	if err != nil {
		t.Fatal(err)
	}
	rt.RegisterAdapter(executor.NewMockAdapter(func(ctx context.Context, inv executor.AdapterInvocation, emit func(executor.ExecEvent)) (executor.AdapterOutput, error) {
		args := `{"instruction":"plan"}`
		if !strings.Contains(inv.Spec.UserPrompt, "make plan") {
			args = `{"instruction":"run workflow","throughStep":"checklist"}`
		}
		return executor.AdapterOutput{FinalText: "Ready\n" + copilotProposalFencePrefix + "\n" + args + "\n" + copilotProposalFenceSuffix}, nil
	}))
	base := projectsPath + "/" + project.ProjectID
	rec := doTestJSON(t, handler, http.MethodPost, base+"/turns", sendTurnInput{RequestID: "start", Text: "run workflow", Mode: turnModeAuto})
	var started Turn
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &started) != nil {
		t.Fatal(rec.Body)
	}
	store.turns.wg.Wait()
	turn, err := store.getTurn(ctx, project.ProjectID, started.TurnID)
	if err != nil || turn.Status != "COMPLETED" || turn.WorkflowProposal == nil || turn.WorkflowProposal.Status != workflowProposed || turn.WorkflowProposal.Message == "" {
		t.Errorf("missing recoverable workflow proposal: %+v (%v)", turn, err)
	}
	rec = doTestJSON(t, handler, http.MethodPost, base+"/turns", sendTurnInput{RequestID: "plan", Text: "make plan", Mode: turnModeAuto})
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &started) != nil {
		t.Fatal(rec.Body)
	}
	store.turns.wg.Wait()
	store.tasks.wg.Wait()
	turn, err = store.getTurn(ctx, project.ProjectID, started.TurnID)
	if err != nil || turn.Status != "COMPLETED" || turn.ProposedTaskID == "" {
		t.Fatalf("expected a plan proposal: %+v (%v)", turn, err)
	}
	proposed, err := lookupTask(ctx, store.db, project.ProjectID, turn.ProposedTaskID)
	if err != nil || proposed.Status != taskProposed {
		t.Fatalf("expected a pending proposal, got %+v (%v)", proposed, err)
	}
	rec = doTestJSON(t, handler, http.MethodGet, base+"/tasks", nil)
	var page taskPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.ModelConfigured || page.SelectionEditConfigured {
		t.Fatal("conversation-only routing enabled task confirmation")
	}
	rec = doTestJSON(t, handler, http.MethodPost, base+"/tasks/"+proposed.TaskID+"/confirm", map[string]any{
		"requestId": "confirm", "expectedRevision": proposed.Revision,
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("unavailable plan role: got HTTP %d, want 503", rec.Code)
	}
}
