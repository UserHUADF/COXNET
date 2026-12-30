package workbench

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func waitForSettledWorkflow(t *testing.T, store *Store, projectID, status string) WorkflowRun {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		run, err := store.latestWorkflow(t.Context(), projectID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status == status {
			return run
		}
		if (run.Status != taskRunning && run.Status != taskQueued) || time.Now().After(deadline) {
			t.Fatalf("expected %s, got %s: %+v", status, run.Status, run.Steps)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func postWorkflowFixture(t *testing.T, handler http.Handler, path string, payload any, want int) WorkflowRun {
	t.Helper()
	rec := doTestJSON(t, handler, http.MethodPost, path, payload)
	var run WorkflowRun
	if rec.Code != want || json.Unmarshal(rec.Body.Bytes(), &run) != nil {
		t.Fatalf("%s: got %d, expected %d: %s", path, rec.Code, want, rec.Body)
	}
	return run
}

func TestWorkflowOfflineNetworkPaperWithManualEvidence(t *testing.T) {
	ctx := t.Context()
	store, id := transitionFixture(t, "complex_network")
	handler := NewHandler(store, nil, HandlerConfig{})
	base := projectsPath + "/" + id + "/workflow"
	edges, err := store.saveWorkspaceDocument(ctx, id, "data/edges.csv", "", "source,target\na,b\nc,d\na,d\n")
	if err != nil {
		t.Fatal(err)
	}
	post := func(path string, payload any, want int) WorkflowRun {
		return postWorkflowFixture(t, handler, base+path, payload, want)
	}
	// Do not leave a partial run behind when a later step needs a model.
	post("", map[string]any{"requestId": "mixed", "throughStep": "question", "networkVersionId": edges.VersionID}, http.StatusServiceUnavailable)
	if _, err := store.db.ExecContext(ctx, "UPDATE projects SET max_model_runs=1, model_runs_used=1 WHERE project_id=?", id); err != nil {
		t.Fatal(err)
	}
	start := map[string]any{"requestId": "local", "throughStep": "dataset", "networkVersionId": edges.VersionID}
	post("", start, http.StatusCreated)
	run := waitForSettledWorkflow(t, store, id, workflowRangeCompleted)
	if run.Steps[0].RequiresModel || !run.Steps[1].RequiresModel || run.AcceptStepKey != "question" {
		t.Fatalf("incorrect offline range: %+v", run)
	}
	if _, err := store.saveWorkspaceDocument(ctx, id, edges.Path, edges.SHA256, "new,data\n"); err != nil {
		t.Fatal(err)
	}
	if replay := post("", start, http.StatusOK); replay.Revision != run.Revision {
		t.Fatal("replay ran a local step twice")
	}
	post("/continue", map[string]any{"requestId": "needs-model", "expectedRevision": run.Revision, "runId": run.RunID}, http.StatusServiceUnavailable)
	accepted := 0
	for i := 1; i < len(run.Steps); i++ {
		step := run.Steps[i]
		if step.RequiresModel {
			if run.AcceptStepKey != step.Key || !step.AcceptMarkdown {
				t.Fatalf("missing manual option for %s", step.Key)
			}
			file, err := store.saveWorkspaceDocument(ctx, id, "research/"+step.Key+".md", "", "# Manual "+step.Key+"\n\nAuthor-supplied text.\n")
			if err != nil {
				t.Fatal(err)
			}
			run = post("/accept", map[string]any{"requestId": "accept-" + step.Key, "runId": run.RunID, "expectedRevision": run.Revision,
				"sourceVersionId": file.VersionID, "stepKey": step.Key}, http.StatusOK)
			if source := run.Steps[i].Source; source == nil || source.SHA256 != file.SHA256 {
				t.Fatalf("missing manual source at %s", step.Key)
			}
			accepted++
		} else {
			post("/continue", map[string]any{"requestId": "local-" + step.Key, "runId": run.RunID, "expectedRevision": run.Revision,
				"throughStep": step.Key}, http.StatusAccepted)
			want := workflowRangeCompleted
			if step.Key == "check" {
				want = workflowDone
			}
			run = waitForSettledWorkflow(t, store, id, want)
		}
	}
	if accepted != 12 || run.Status != workflowDone || !run.Steps[4].NetworkResults {
		t.Fatalf("expected manual draft and local artifacts: %+v", run)
	}
	_, baseline, err := store.workflowArtifact(ctx, id, run.RunID, "baseline")
	if err != nil || !strings.Contains(baseline, edges.SHA256) || !strings.Contains(baseline, "N = 4") {
		t.Fatalf("local execution lost the pinned input: %q (%v)", baseline, err)
	}
	if p, err := store.getProject(ctx, id); err != nil || p.ModelRunsUsed != 1 {
		t.Fatalf("unexpected model budget after offline run: %+v (%v)", p, err)
	}
}

func TestWorkflowOfflineSoftwareResolvesActualProgramSources(t *testing.T) {
	for _, fixture := range []struct {
		name, member string
		local        bool
	}{
		{"direct.py", "", true},
		{"source.zip", "src/main.py", true},
		{"manual.zip", "docs/manual.md", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			ctx := t.Context()
			store, id := transitionFixture(t, "software_registration")
			const source = "print('Offline example')\n"
			var body bytes.Buffer
			if fixture.member == "" {
				body.WriteString(source)
			} else {
				z := zip.NewWriter(&body)
				file, err := z.Create(fixture.member)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := file.Write([]byte(source)); err != nil {
					t.Fatal(err)
				}
				if err := z.Close(); err != nil {
					t.Fatal(err)
				}
			}
			material, _, err := store.saveMaterial(ctx, id, fixture.name, &body)
			if err != nil {
				t.Fatal(err)
			}
			h := NewHandler(store, nil, HandlerConfig{})
			path := projectsPath + "/" + id + "/workflow"
			start := map[string]any{"requestId": "start", "throughStep": "sources",
				"software": map[string]any{"materialIds": []string{material.MaterialID}}}
			postWorkflowFixture(t, h, path, start, http.StatusCreated)
			run := waitForSettledWorkflow(t, store, id, workflowRangeCompleted)
			if run.AcceptStepKey != "manuscript" || run.Steps[2].RequiresModel == fixture.local {
				t.Fatalf("unexpected plan: %+v", run.Steps)
			}
			if replay := postWorkflowFixture(t, h, path, start, http.StatusOK); replay.Revision != run.Revision {
				t.Fatal("resolving program sources changed the launch receipt")
			}
			doc, err := store.saveWorkspaceDocument(ctx, id, "manual.md", "", "# Manual")
			if err != nil {
				t.Fatal(err)
			}
			run = postWorkflowFixture(t, h, path+"/accept", map[string]any{
				"requestId": "accept", "runId": run.RunID, "expectedRevision": run.Revision, "stepKey": "manuscript", "sourceVersionId": doc.VersionID,
			}, http.StatusOK)
			resume := map[string]any{"requestId": "resume", "runId": run.RunID, "expectedRevision": run.Revision}
			if !fixture.local {
				postWorkflowFixture(t, h, path+"/continue", resume, http.StatusServiceUnavailable)
				return
			}
			postWorkflowFixture(t, h, path+"/continue", resume, http.StatusAccepted)
			finished := waitForSettledWorkflow(t, store, id, workflowDone)
			_, program, err := store.workflowArtifact(ctx, id, finished.RunID, "program")
			if err != nil || !strings.Contains(program, source) || strings.HasPrefix(program, softwareSampleHeading) {
				t.Fatalf("expected real source in the program artifact: %q (%v)", program, err)
			}
			if project, err := store.getProject(ctx, id); err != nil || project.ModelRunsUsed != 0 {
				t.Fatal("offline registration used the model budget")
			}
		})
	}
}

func TestWorkflowOfflineQueueRestartThenBindFirstModel(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	project, _, err := store.createProject(ctx, createProjectInput{RequestID: "network", Title: "Network", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	id := project.ProjectID
	original, _, err := store.applyWorkflow(ctx, id, workflowStart, workflowRequest{RequestID: "local", ThroughStep: "dataset"}, false)
	if err != nil || original.Status != taskQueued {
		t.Fatalf("queue: %+v (%v)", original, err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ResumeQueuedTasks(ctx, nil); err != nil {
		t.Fatal(err)
	}
	run := waitForSettledWorkflow(t, store, id, workflowRangeCompleted)
	model, calls := startFixtureModelServer(t, func(_ int, _ []byte) (int, string) { return 200, "# Question" })
	base := projectsPath + "/" + id + "/workflow"
	withModel := NewHandler(store, nil, HandlerConfig{Model: model})
	postWorkflowFixture(t, withModel, base+"/continue", map[string]any{"requestId": "question", "runId": run.RunID, "expectedRevision": run.Revision,
		"throughStep": "question"}, http.StatusAccepted)
	run = waitForSettledWorkflow(t, store, id, workflowRangeCompleted)
	if run.Model != "fixture-model" || run.modelConnection != model.ConnectionFingerprint() || calls.Load() != 1 {
		t.Fatalf("first model range was not pinned: %+v", run)
	}
	other, otherCalls := startFixtureModelServer(t, func(_ int, _ []byte) (int, string) { return 200, "# Wrong provider" })
	moved := NewHandler(store, nil, HandlerConfig{Model: other})
	postWorkflowFixture(t, moved, base+"/continue", map[string]any{"requestId": "changed", "runId": run.RunID,
		"expectedRevision": run.Revision, "throughStep": "literature"}, http.StatusConflict)
	offline := NewHandler(store, nil, HandlerConfig{})
	postWorkflowFixture(t, offline, base+"/rerun", map[string]any{"requestId": "rerun", "runId": run.RunID,
		"expectedRevision": run.Revision, "stepKey": "dataset"}, http.StatusAccepted)
	run = waitForSettledWorkflow(t, store, id, workflowRangeCompleted)
	if run.Steps[0].ArtifactCount != 2 || run.Steps[1].Status != workflowStepStale || otherCalls.Load() != 0 || calls.Load() != 1 {
		t.Fatal("a local rerun must invalidate downstream work without dispatching a model")
	}
}
