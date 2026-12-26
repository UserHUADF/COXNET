package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"research-agent/internal/executor"
	"research-agent/internal/inference"
	"research-agent/internal/literature"
)

func TestComplexNetworkPaperEndToEnd(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	project, _, err := store.createProject(ctx, createProjectInput{RequestID: "network-write", Title: "Graph study", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	pid := project.ProjectID
	const doi = "10.5555/graph-fixture"
	if _, _, err := store.saveCitation(ctx, pid, literature.Work{DOI: doi, Title: "Graph fixture"}); err != nil {
		t.Fatal(err)
	}
	edges, err := store.saveWorkspaceDocument(ctx, pid, "data/social.csv", "", "source,target,weight,time\nprivate-a,b,2,0\nb,private-a,4,2\nb,c,3,4\n")
	if err != nil {
		t.Fatal(err)
	}
	model, calls := startFixtureModelServer(t, func(call int, body []byte) (int, string) {
		var req struct{ Messages []inference.Message }
		if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) < 2 {
			return 400, "missing prompt"
		}
		in := req.Messages[len(req.Messages)-1].Content
		if !strings.Contains(in, edges.SHA256) || !strings.Contains(in, "N = 3，E = 3") ||
			!strings.Contains(in, "paired-control") || !strings.Contains(in, doi) || strings.Contains(in, "private-a") ||
			strings.Contains(in, "newer-reference") || !strings.Contains(in, "writing-goal") || !strings.Contains(in, "\"language\":\"en\"") {
			t.Errorf("call %d has missing or unfrozen inputs", call)
		}
		if !strings.Contains(in, "静态图总权重 9") || !strings.Contains(in, "等宽分为 2 窗") ||
			(call >= 4) != strings.Contains(in, "均匀随机均值") ||
			(call >= 4) != strings.Contains(in, "## 同预算删边实验") ||
			(call >= 4) != strings.Contains(in, "## 全局传递性与度保持零模型") {
			t.Errorf("baseline appeared at wrong time on call %d", call)
		}
		if call == 12 && (!strings.Contains(in, "section-10") || !strings.Contains(in, "section-11")) {
			t.Error("revised manuscript missing draft or review")
		}
		return 200, fmt.Sprintf("# section-%d\n\nGraph study [@%s]", call, citationKey(doi))
	})
	handler := NewHandler(store, nil, HandlerConfig{Model: model})
	_, receipt := wave4CRunComparisonTask(t, handler, pid, "data/paired.csv", "baseline,variant\n4,9\n6,3\n", "paired-control")
	base := projectsPath + "/" + pid + "/workflow"
	post := func(suffix string, payload any, code int) WorkflowRun {
		t.Helper()
		res := doTestJSON(t, handler, http.MethodPost, base+suffix, payload)
		if res.Code != code {
			t.Fatalf("POST %s expected %d, got %d %s", suffix, code, res.Code, res.Body)
		}
		var run WorkflowRun
		if err := json.Unmarshal(res.Body.Bytes(), &run); err != nil {
			t.Fatal(err)
		}
		return run
	}
	wait := func(status string, expectedCalls int32) WorkflowRun {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for {
			run, err := store.latestWorkflow(ctx, pid)
			if err != nil || run.Status == taskFailed || time.Now().After(deadline) {
				t.Fatalf("waiting for %s: %s %+v %v", status, run.Status, run.Steps, err)
			}
			if run.Status == status && calls.Load() == expectedCalls {
				return run
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	opt := networkOptions{WeightColumn: 3, TimeColumn: 4, TimeBins: 2, EdgeBudget: 2}
	local := doTestJSON(t, handler, http.MethodPost, base+"/network-experiment", map[string]any{
		"networkVersionId": edges.VersionID, "networkDirected": true, "networkOptions": opt,
	})
	var exports map[string]string
	if local.Code != 200 || json.Unmarshal(local.Body.Bytes(), &exports) != nil || calls.Load() != 0 {
		t.Fatalf("local experiment: %d %s", local.Code, local.Body)
	}
	input := map[string]any{"requestId": "start", "networkVersionId": edges.VersionID, "networkDirected": true, "networkOptions": opt,
		"paper": paperOptions{Language: "en", Outline: "writing-goal"}, "evidenceTaskIds": []string{receipt.TaskID}}
	start := post("", input, 201)
	if start.WorkflowKey != "complex-network-v1" || !start.Checkpoints || start.Language != "en" || len(start.Steps) != 15 || len(start.EvidenceTasks) != 1 {
		t.Fatalf("bad workflow settings: %+v", start)
	}
	one := wait(workflowWaiting, 3)
	if one.Steps[3].Status != taskSucceeded || one.Steps[4].Status == taskSucceeded {
		t.Fatal("first confirmation must precede the baseline")
	}
	if _, err := store.saveWorkspaceDocument(ctx, pid, edges.Path, edges.SHA256, "a,b\nc,d"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.saveCitation(ctx, pid, literature.Work{DOI: "10.5555/newer-reference", Title: "Not part of this run"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	handler = NewHandler(store, nil, HandlerConfig{Model: model})
	if replay := post("", input, 200); replay.RunID != one.RunID {
		t.Fatal("replay created another workflow")
	}
	input["networkOptions"] = networkOptions{WeightColumn: 3, TimeColumn: 4, TimeBins: 2, EdgeBudget: 1}
	post("", input, 409)
	input["networkOptions"] = opt
	input["networkDirected"] = false
	post("", input, 409)
	resume := func(run WorkflowRun, id string) {
		post("/continue", map[string]any{"requestId": id, "runId": run.RunID, "expectedRevision": run.Revision}, 202)
	}
	resume(one, "protocol-ok")
	two := wait(workflowWaiting, 5)
	if two.NetworkOptions != opt || !two.Steps[4].NetworkResults {
		t.Fatal("missing frozen experiment after restart")
	}
	if two.Steps[6].Status != taskSucceeded || two.Steps[7].Status == taskSucceeded {
		t.Fatal("second confirmation must precede writing")
	}
	resume(two, "outline-ok")
	done := wait(workflowDone, 12)
	for _, s := range done.Steps {
		if s.Status != taskSucceeded || s.ArtifactID == "" {
			t.Errorf("incomplete stage: %+v", s)
		}
	}
	file, err := store.saveWorkflowManuscript(ctx, pid, done.RunID, done.Steps[13].ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := store.readWorkspaceDocument(file)
	if err != nil || !strings.Contains(doc.Content, "section-12") {
		t.Fatalf("wrong manuscript: %v, %s", err, doc.Content)
	}
	_, report, err := store.workflowArtifact(ctx, pid, done.RunID, "check")
	if err != nil || !strings.Contains(report, file.SHA256) || !strings.Contains(report, "未验收") {
		t.Fatalf("missing check for actual revised manuscript: %v %s", err, report)
	}
	post("/rerun", map[string]any{"requestId": "repeat-baseline", "runId": done.RunID, "expectedRevision": done.Revision, "stepKey": "baseline"}, 202)
	repeated := wait(workflowRangeCompleted, 12)
	if repeated.Steps[4].ArtifactCount != 2 || repeated.Steps[5].Status != workflowStepStale {
		t.Fatal("rerun did not preserve the old baseline and invalidate the analysis")
	}
	prefix := base + "/" + done.RunID + "/steps/baseline/artifacts/"
	history := doTestJSON(t, handler, http.MethodGet, strings.TrimSuffix(prefix, "/"), nil)
	var versions struct{ Items []workflowArtifactRecord }
	if history.Code != 200 || json.Unmarshal(history.Body.Bytes(), &versions) != nil || len(versions.Items) != 2 ||
		!versions.Items[0].NetworkResults || !versions.Items[1].NetworkResults {
		t.Fatalf("missing figure links in history: %s", history.Body)
	}
	for _, id := range []string{done.Steps[4].ArtifactID, repeated.Steps[4].ArtifactID} {
		for _, ext := range []string{"svg", "csv"} {
			res := doTestJSON(t, handler, http.MethodGet, prefix+id+"/network."+ext, nil)
			if res.Code != 200 || res.Header().Get("X-Source-Artifact-ID") != id ||
				res.Header().Get("X-Source-SHA256") != edges.SHA256 || res.Body.String() != exports[ext] {
				t.Errorf("wrong %s for artifact %s: HTTP %d", ext, id, res.Code)
			}
		}
	}
	for _, bad := range []string{prefix + done.Steps[3].ArtifactID, strings.Replace(prefix, pid, "other", 1) + done.Steps[4].ArtifactID} {
		if res := doTestJSON(t, handler, http.MethodGet, bad+"/network.csv", nil); res.Code != 404 {
			t.Errorf("unexpected access to unrelated artifact: %d", res.Code)
		}
	}
}

func TestComplexNetworkLocalStepsAtModelLimit(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	p, _, err := store.createProject(ctx, createProjectInput{RequestID: "limit", Title: "Graph", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.saveWorkspaceDocument(ctx, p.ProjectID, "data/edges.csv", "", "a,b\nb,c")
	if err != nil {
		t.Fatal(err)
	}
	model, calls := startFixtureModelServer(t, func(int, []byte) (int, string) { return 200, "# Test" })
	handler := NewHandler(store, nil, HandlerConfig{Model: model})
	path := projectsPath + "/" + p.ProjectID + "/workflow"
	setLimit := func(n int) {
		t.Helper()
		if _, err := store.db.ExecContext(ctx, "UPDATE projects SET max_model_runs = ? WHERE project_id = ?", n, p.ProjectID); err != nil {
			t.Fatal(err)
		}
	}
	var run WorkflowRun
	submit := func(action, id string, wantCode int, wantStatus string, wantCalls int32) {
		t.Helper()
		body := map[string]any{"requestId": id}
		if action == "" {
			body["networkVersionId"], body["throughStep"] = file.VersionID, "manuscript"
		} else {
			body["runId"], body["expectedRevision"] = run.RunID, run.Revision
			if action == "/rerun" {
				body["stepKey"] = "check"
			}
		}
		resp := doTestJSON(t, handler, http.MethodPost, path+action, body)
		if resp.Code != wantCode {
			t.Fatalf("%s: HTTP %d, want %d: %s", id, resp.Code, wantCode, resp.Body)
		}
		store.tasks.wg.Wait()
		run, err = store.latestWorkflow(ctx, p.ProjectID)
		if err != nil || run.Status != wantStatus || calls.Load() != wantCalls {
			t.Fatalf("%s: status %s, calls %d: %v", id, run.Status, calls.Load(), err)
		}
	}
	setLimit(3)
	submit("", "start", 201, workflowWaiting, 3)
	submit("/continue", "baseline", 202, workflowPaused, 3)
	if run.Steps[4].Status != taskSucceeded || run.Steps[run.step].Key != "analysis" {
		t.Fatalf("expected pause after local baseline: %+v", run.Steps)
	}
	submit("/continue", "analysis-blocked", 429, workflowPaused, 3)
	setLimit(12)
	submit("/continue", "analysis", 202, workflowWaiting, 5)
	submit("/continue", "write", 202, workflowRangeCompleted, 12)
	submit("/continue", "check", 202, workflowDone, 12)
	submit("/rerun", "recheck", 202, workflowDone, 12)
	if run.Steps[14].ArtifactCount != 2 {
		t.Fatal("expected both local check reports")
	}
}

func TestComplexNetworkExecutorRejectsUnfrozenOutputBeforeSaving(t *testing.T) {
	store, handler := setupHermeticExecutorStore(t)
	ctx := t.Context()
	rt, err := store.ExecutorRuntime()
	if err != nil {
		t.Fatal(err)
	}
	rt.RegisterAdapter(executor.NewMockAdapter(func(_ context.Context, inv executor.AdapterInvocation, _ func(executor.ExecEvent)) (executor.AdapterOutput, error) {
		patch := []byte(`{"locked_terms":[{"canonical":"unverified"}]}`)
		if err := os.WriteFile(filepath.Join(inv.Sandbox.OutDir, "blackboard-patch.json"), patch, 0o600); err != nil {
			return executor.AdapterOutput{}, err
		}
		out := "# Question [@ref-unverified]"
		return executor.AdapterOutput{FinalText: out}, os.WriteFile(filepath.Join(inv.Sandbox.OutDir, "deliverable.md"), []byte(out), 0o600)
	}))
	p, _, err := store.createProject(ctx, createProjectInput{RequestID: "frozen", Title: "Graph", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	res := doTestJSON(t, handler, http.MethodPost, projectsPath+"/"+p.ProjectID+"/workflow", map[string]any{"requestId": "start", "throughStep": "question"})
	if res.Code != http.StatusCreated {
		t.Fatal(res.Body)
	}
	store.tasks.wg.Wait()
	run, err := store.latestWorkflow(ctx, p.ProjectID)
	if err != nil || run.Status != taskFailed || !strings.Contains(run.Steps[1].Message, "文献键") {
		t.Fatalf("missing citation failure: %v %+v", err, run.Steps)
	}
	if board, _, err := store.LoadProjectBlackboard(ctx, p.ProjectID); err != nil || !board.IsEmpty() {
		t.Errorf("rejected output changed project blackboard: %+v, %v", board, err)
	}
	if m := lookupExecutorRunModelQuery(ctx, store.db, p.ProjectID, run.Steps[1].TaskID); m != "" {
		t.Errorf("rejected output recorded a passing run for %q", m)
	}
}

func TestComplexNetworkTheoreticalPaperWithExecutor(t *testing.T) {
	store, handler := setupHermeticExecutorStore(t)
	rt, err := store.ExecutorRuntime()
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	rt.RegisterAdapter(executor.NewMockAdapter(func(ctx context.Context, inv executor.AdapterInvocation, emit func(executor.ExecEvent)) (executor.AdapterOutput, error) {
		spec := inv.Spec
		n := calls.Add(1)
		if len(spec.WorkspaceFiles) != 0 || len(spec.ReadOnlyMaterials) != 0 || spec.AllowWebSearch ||
			!slices.Contains(spec.Skills, "complex-networks") || !strings.Contains(spec.UserPrompt, "未绑定边表") {
			t.Errorf("stage %d missing isolated network context", n)
		}
		if n == 11 && spec.Role != executor.RoleBlindReview || n == 12 && spec.Role != executor.RoleRevision {
			t.Errorf("wrong role for stage %d: %s", n, spec.Role)
		}
		out := fmt.Sprintf("# 理论稿 %d\n\n待补证明", n)
		return executor.AdapterOutput{FinalText: out, NumTurns: 1}, os.WriteFile(filepath.Join(inv.Sandbox.OutDir, "deliverable.md"), []byte(out), 0o600)
	}))
	p, _, err := store.createProject(t.Context(), createProjectInput{RequestID: "theory", Title: "图谱界", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.saveWorkspaceDocument(t.Context(), p.ProjectID, "data/other.csv", "", "private,evidence"); err != nil {
		t.Fatal(err)
	}
	res := doTestJSON(t, handler, http.MethodPost, projectsPath+"/"+p.ProjectID+"/workflow", map[string]any{"requestId": "start", "checkpoints": false})
	if res.Code != 201 {
		t.Fatal(res.Body.String())
	}
	deadline := time.Now().Add(25 * time.Second)
	for {
		run, err := store.latestWorkflow(t.Context(), p.ProjectID)
		if err != nil || run.Status == taskFailed || time.Now().After(deadline) {
			t.Fatalf("executor workflow %s: %v %+v", run.Status, err, run.Steps)
		}
		if run.Status == workflowDone {
			_, baseline, err := store.workflowArtifact(t.Context(), p.ProjectID, run.RunID, "baseline")
			if err != nil || !strings.Contains(baseline, "未执行") || calls.Load() != 12 {
				t.Fatalf("unexpected output %v %s calls=%d", err, baseline, calls.Load())
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestNetworkPreviewWithoutModel(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	handler := NewHandler(store, nil, HandlerConfig{})
	p, _, err := store.createProject(ctx, createProjectInput{RequestID: "preview", Title: "Graph", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.saveWorkspaceDocument(ctx, p.ProjectID, "data/test.tsv", "", "src\tdst\nprivate-a\tb\nb\tprivate-a\nb\tc\nc\tc\n\td")
	if err != nil {
		t.Fatal(err)
	}
	// A newer version at the same path must not change the selected graph.
	if _, err := store.saveWorkspaceDocument(ctx, p.ProjectID, file.Path, file.SHA256, "x\ty"); err != nil {
		t.Fatal(err)
	}
	path := projectsPath + "/" + p.ProjectID + "/workflow/network-profile/" + file.VersionID
	for _, directed := range []bool{false, true} {
		res := doTestJSON(t, handler, http.MethodGet, fmt.Sprintf("%s?directed=%t", path, directed), nil)
		var profile struct {
			Nodes, Edges, Rows, Invalid, Loops, Duplicates, Largest int
			Directed, BaselineEligible                              bool
			SHA256                                                  string
		}
		wantEdges := 2
		if directed {
			wantEdges = 3
		}
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &profile) != nil || profile.SHA256 != file.SHA256 ||
			profile.Directed != directed || profile.Nodes != 3 || profile.Edges != wantEdges || profile.Rows != 5 ||
			profile.Duplicates != 3-wantEdges || profile.Invalid != 1 || profile.Loops != 1 || profile.Largest != 3 ||
			!profile.BaselineEligible || strings.Contains(res.Body.String(), "private-a") || strings.Contains(res.Body.String(), "均匀随机") {
			t.Fatalf("unexpected preview: %d %s", res.Code, res.Body)
		}
	}
	if res := doTestJSON(t, handler, http.MethodGet, path+"?directed=bad", nil); res.Code != 400 {
		t.Errorf("invalid direction: %d", res.Code)
	}
	if res := doTestJSON(t, handler, http.MethodGet, strings.Replace(path, p.ProjectID, "other", 1)+"?directed=false", nil); res.Code != 422 {
		t.Errorf("wrong project: %d", res.Code)
	}
	var runs int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatalf("preview started a workflow: %d %v", runs, err)
	}
}

func TestComplexNetworkInputValidation(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := NewHandler(store, nil, HandlerConfig{})
	create := func(id, template string) Project {
		p, _, err := store.createProject(t.Context(), createProjectInput{RequestID: id, Title: id, TemplateID: template})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := create("one", "complex_network"), create("two", "paper")
	edges, err := store.saveWorkspaceDocument(t.Context(), a.ProjectID, "data/net.csv", "", "src,dst\na,b")
	if err != nil {
		t.Fatal(err)
	}
	invalid, err := store.saveWorkspaceDocument(t.Context(), a.ProjectID, "data/bad.csv", "", "src,dst\nx,x")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		p  Project
		id string
	}{{b, edges.VersionID}, {a, invalid.VersionID}, {a, ""}, {a, "unknown-version"}} {
		r := doTestJSON(t, handler, http.MethodPost, projectsPath+"/"+tc.p.ProjectID+"/workflow",
			map[string]any{"requestId": "wrong", "networkVersionId": tc.id, "networkDirected": true})
		if r.Code != 422 || !strings.Contains(r.Body.String(), "INVALID_NETWORK_INPUT") {
			t.Errorf("invalid graph input: %d %s", r.Code, r.Body)
		}
	}
	stages := workflowStages[projectWorkflowKey(a.TemplateID)]
	order := make([]string, len(stages))
	for i, s := range stages {
		order[i] = s.key
	}
	if len(order) != 15 {
		t.Fatalf("missing network stages: %v", order)
	}
	order[5], order[6] = order[6], order[5]
	if _, err := validateWorkflowStepOrder("complex-network-v1", order); err == nil {
		t.Error("analysis may not follow outline")
	}
}
