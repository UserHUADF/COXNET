package workbench

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"research-agent/internal/literature"
)

// Every registered revision must form an executable order, including revisions
// only reachable through saved runs. Each edge must be enforced at launch.
func TestWorkflowDefinitionGraph(t *testing.T) {
	for key, stages := range workflowStages {
		t.Run(key, func(t *testing.T) {
			var order []string
			seen := map[string]int{}
			for i, stage := range stages {
				if _, duplicate := seen[stage.key]; duplicate || stage.key == "" {
					t.Fatalf("invalid key %q", stage.key)
				}
				for j, dep := range stage.dependsOn {
					position, exists := seen[dep]
					if !exists || stages[position].optional || slices.Contains(stage.dependsOn[:j], dep) {
						t.Fatalf("invalid prerequisite %s of %s", dep, stage.key)
					}
				}
				seen[stage.key] = i
				order = append(order, stage.key)
			}
			if _, err := validateWorkflowStepOrder(key, order); err != nil {
				t.Fatalf("default order rejected: %v", err)
			}
			for i, stage := range stages {
				for _, dep := range stage.dependsOn {
					invalid := slices.Clone(order)
					invalid[i], invalid[seen[dep]] = dep, stage.key
					if _, err := validateWorkflowStepOrder(key, invalid); !errors.Is(err, errWorkflowStepOrder) {
						t.Fatalf("allowed %s before %s", stage.key, dep)
					}
				}
			}
		})
	}
}

// The same contract drives the template gallery, a project's launch form and
// the active run. Source counts are live, while the run retains its own inputs.
func TestWorkflowPlanContract(t *testing.T) {
	ctx := t.Context()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := NewHandler(store, nil, HandlerConfig{})
	read := func(path string, target any) {
		t.Helper()
		res := doTestJSON(t, handler, http.MethodGet, path, nil)
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), target) != nil {
			t.Fatalf("%s returned %d %s", path, res.Code, res.Body)
		}
	}
	var catalog struct{ Items []projectTemplate }
	read("/api/v1/templates", &catalog)
	checked := 0
	for _, entry := range catalog.Items {
		if entry.Kind != "workflow" {
			continue
		}
		checked++
		t.Run(entry.ID, func(t *testing.T) {
			project, _, err := store.createProject(ctx, createProjectInput{
				RequestID: "plan-" + entry.ID, Title: "Planning " + entry.ID, TemplateID: entry.ID,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.ExecContext(ctx,
				"UPDATE projects SET max_model_runs = 9, model_runs_used = 4 WHERE project_id = ?", project.ProjectID); err != nil {
				t.Fatal(err)
			}
			path := projectsPath + "/" + project.ProjectID + "/workflow"
			type preview struct {
				Steps                                              []projectTemplateStep
				DefaultCheckpoints                                 *bool
				DefaultMaxStepRetries, MaxModelRuns, ModelRunsUsed int
				VerifiedSourceCount                                *int
				Run                                                *WorkflowRun
			}
			var before preview
			read(path, &before)
			if !reflect.DeepEqual(before.Steps, entry.Steps) || before.Run != nil ||
				before.DefaultCheckpoints == nil || *before.DefaultCheckpoints != *entry.Defaults.Checkpoints ||
				before.DefaultMaxStepRetries != entry.Defaults.MaxStepRetries ||
				before.MaxModelRuns != 9 || before.ModelRunsUsed != 4 {
				t.Fatalf("preflight contract drift for %s: %+v", entry.ID, before)
			}
			if workflowUsesLiterature(entry.Revision) {
				if before.VerifiedSourceCount == nil || *before.VerifiedSourceCount != 0 {
					t.Fatal("unexpected sources in new project")
				}
				if _, _, err := store.saveCitation(ctx, project.ProjectID,
					literature.Work{DOI: "10.5555/plan", Title: "Fixture"}); err != nil {
					t.Fatal(err)
				}
			} else if before.VerifiedSourceCount != nil {
				t.Fatal("unrelated workflow exposed a source count")
			}
			// Bypass worker dispatch; checking this contract needs no API key.
			_, _, err = store.applyWorkflow(ctx, project.ProjectID, workflowStart, workflowRequest{RequestID: "start"}, true)
			if err != nil {
				t.Fatal(err)
			}
			if before.VerifiedSourceCount != nil {
				if _, _, err := store.saveCitation(ctx, project.ProjectID,
					literature.Work{DOI: "10.5555/later", Title: "Later"}); err != nil {
					t.Fatal(err)
				}
			}
			var after preview
			read(path, &after)
			if after.Run == nil || len(after.Run.Steps) != len(before.Steps) {
				t.Fatal("missing queued steps")
			}
			for i, step := range after.Run.Steps {
				if !reflect.DeepEqual(step.projectTemplateStep, before.Steps[i]) {
					t.Fatalf("run mismatch on %s: %+v", step.Key, step)
				}
			}
			if before.VerifiedSourceCount != nil && (after.VerifiedSourceCount == nil ||
				*after.VerifiedSourceCount != 2 || after.Run.SourceCount != 1) {
				t.Fatal("live source count overwrote the run's frozen snapshot")
			}
		})
	}
	if checked != 18 {
		t.Fatalf("expected 18 workflow templates, checked %d", checked)
	}
}

func TestProposalReorderedDefenseAndSectionAssembly(t *testing.T) {
	const defense = "# Defense only\n\nHow is the sample selected?"
	fixture := newProposalFixture(t, []proposalModelReply{
		{body: "# Outline"}, {body: "section-B"}, {body: defense}, {body: "section-A"},
		{body: "section-C"}, {body: "section-D"}, {body: "section-E"}, {body: "section-F"},
	}, "", "", "excluded-fixture")
	order := []string{"sources", "outline", "literature", "defense", "background", "objectives", "methods", "feasibility", "schedule", "manuscript", "check"}
	invalid := append(slices.Delete(slices.Clone(order), 3, 4), "defense")
	payload := func(keys []string) string {
		input, _ := json.Marshal(map[string]any{"requestId": "reordered", "stepOrder": keys, "checkpoints": false})
		return string(input)
	}
	body := fixture.request(http.MethodPost, fixture.base, payload(invalid), http.StatusUnprocessableEntity)
	if !strings.Contains(body, "INVALID_STEP_ORDER") || fixture.calls.Load() != 0 {
		t.Fatalf("check requires defense before starting: %s", body)
	}
	// Previously saved runs retain their indices even after the dependency fix.
	opt, _ := json.Marshal(map[string]any{"stepOrder": invalid})
	legacy := workflowStagesForRun(proposalWorkflow, string(opt))
	for i, stage := range legacy {
		if stage.key != invalid[i] {
			t.Fatal("legacy artifacts were remapped")
		}
	}
	blocked := WorkflowRun{RunID: "legacy", Revision: 5, Status: workflowRangeCompleted,
		WorkflowKey: proposalWorkflow, optionsJSON: string(opt), step: slices.Index(invalid, "check")}
	continueRequest := workflowRequest{RunID: blocked.RunID, ExpectedRevision: blocked.Revision}
	if _, err := planWorkflowTransition(blocked, legacy, workflowContinue, continueRequest); !errors.Is(err, errWorkflowHistoricalOrder) {
		t.Fatalf("historical order was allowed to continue: %v", err)
	}
	if steps := workflowProposalSteps(legacy, blocked.step, nil); len(steps) != 0 {
		t.Fatalf("unreachable steps in conversation: %+v", steps)
	}
	for _, auto := range []bool{false, true} {
		if err := new(workflowProposalRecord).validateContinuation(blocked, auto); !errors.Is(err, errWorkflowHistoricalOrder) {
			t.Fatalf("historical conversation confirmation: %v", err)
		}
	}
	fixture.request(http.MethodPost, fixture.base, payload(order), http.StatusCreated)
	run := fixture.waitFor(workflowDone)
	manuscript := fixture.artifact(run.RunID, "manuscript")
	if strings.Contains(manuscript, defense) || fixture.artifact(run.RunID, "defense") != defense {
		t.Fatal("defense and manuscript must remain separate artifacts")
	}
	for _, section := range []string{"section-B", "section-A", "section-C", "section-D", "section-E", "section-F"} {
		var ok bool
		_, manuscript, ok = strings.Cut(manuscript, section)
		if !ok {
			t.Fatalf("%s missing or out of order", section)
		}
	}
}

func TestWorkflowProposalExcludesPlannedSkips(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "experiment")
	_, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{
		RequestID: "start", ThroughStep: "scope", SkippedSteps: []string{"checklist"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.claimQueuedTask(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.finishTask(ctx, id, task, taskSucceeded, "", taskResult{markdown: "# Scope"}); err != nil {
		t.Fatal(err)
	}
	run := waitForSettledWorkflow(t, store, id, workflowRangeCompleted)
	p, err := store.workflowProposalOptions(ctx, Project{ProjectID: id, TemplateID: "experiment"}, turnModeConfirm)
	if err != nil || p == nil || len(p.Steps) != 1 || p.Steps[0].Key != "plan" {
		t.Fatalf("incorrect conversation options: %+v (%v)", p, err)
	}
	if !errors.Is(p.selectScope("write", "checklist"), errInvalidTaskProposal) {
		t.Fatal("conversation could still select the omitted step")
	}
	if err := p.selectScope("write", "plan"); err != nil {
		t.Fatal(err)
	}
	if err := p.validateContinuation(run, false); err != nil {
		t.Fatal(err)
	}
	p.Steps = append(p.Steps, workflowStepDefinition{Key: "checklist"})
	p.Scope.EndStep = "checklist"
	if !errors.Is(p.validateContinuation(run, false), errWorkflowProposalStale) {
		t.Fatal("pre-upgrade proposal should require review")
	}
}
