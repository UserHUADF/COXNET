package workbench

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"research-agent/internal/netsci"
)

func uploadNetworkArchive(t *testing.T, h http.Handler, body []byte, requestID string, want int) []byte {
	t.Helper()
	url := "http://127.0.0.1" + projectsPath + "/archive-import"
	if requestID == "" {
		url += "/preview"
	}
	req := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/zip")
	req.Header.Set("X-Request-Id", requestID)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("archive %s: HTTP %d want %d: %s", requestID, res.Code, want, res.Body)
	}
	return res.Body.Bytes()
}

func TestProjectArchiveNetworkRoundTrip(t *testing.T) {
	ctx := t.Context()
	src, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	p, _, err := src.createProject(ctx, createProjectInput{RequestID: "source", Title: "Network", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	edges, err := os.ReadFile("../../docs/assets/network-example.csv")
	if err != nil {
		t.Fatal(err)
	}
	file, err := src.saveWorkspaceDocument(ctx, p.ProjectID, "data/edges.csv", "", string(edges))
	if err != nil {
		t.Fatal(err)
	}
	model, calls := startFixtureModelServer(t, func(int, []byte) (int, string) { return 200, "# Test" })
	h := NewHandler(src, nil, HandlerConfig{Model: model})
	path := projectsPath + "/" + p.ProjectID + "/workflow"
	start := doTestJSON(t, h, http.MethodPost, path, map[string]any{
		"requestId": "launch", "checkpoints": false, "throughStep": "baseline",
		"networkVersionId": file.VersionID, "networkDirected": true,
		"networkOptions": networkOptions{WeightColumn: 3, TimeColumn: 4, TimeBins: 6, EdgeBudget: 14},
	})
	if start.Code != http.StatusCreated {
		t.Fatal(start.Body)
	}
	src.tasks.wg.Wait()
	run, err := src.latestWorkflow(ctx, p.ProjectID)
	if err != nil || run.Status != workflowRangeCompleted || !run.Steps[4].NetworkResults {
		t.Fatalf("expected baseline: %+v, %v", run, err)
	}
	prefix := path + "/" + run.RunID + "/steps/baseline/artifacts/"
	want := map[string]string{}
	for _, ext := range []string{"csv", "svg"} {
		res := doTestJSON(t, h, http.MethodGet, prefix+run.Steps[4].ArtifactID+"/network."+ext, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), file.SHA256) {
			t.Fatalf("missing original %s", ext)
		}
		want[ext] = res.Body.String()
	}
	repeat := doTestJSON(t, h, http.MethodPost, path+"/rerun", map[string]any{
		"requestId": "repeat", "runId": run.RunID, "expectedRevision": run.Revision, "stepKey": "baseline",
	})
	if repeat.Code != http.StatusAccepted {
		t.Fatal(repeat.Body)
	}
	src.tasks.wg.Wait()
	// Historical measurements must not require a new source lookup or rerun.
	if err := src.deleteWorkspaceFile(ctx, p.ProjectID, file.Path); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if _, err := src.buildProjectArchive(ctx, p.ProjectID, &archive); err != nil {
		t.Fatal(err)
	}
	dst, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	handler := NewHandler(dst, nil, HandlerConfig{})
	var preview ProjectArchivePreview
	if err := json.Unmarshal(uploadNetworkArchive(t, handler, archive.Bytes(), "", 200), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Artifacts) != 6 || preview.Artifacts[4].NetworkResult == nil || preview.Artifacts[5].NetworkResult == nil ||
		*preview.Artifacts[4].NetworkResult != *preview.Artifacts[5].NetworkResult || len(preview.WorkspaceFiles) != 0 {
		t.Fatalf("expected two versions referencing the same measurement object: %+v", preview)
	}
	bad := tamperArchiveObject(t, archive.Bytes(), preview.Artifacts[4].NetworkResult.SHA256, []byte("broken"))
	uploadNetworkArchive(t, handler, bad, "", 422)
	uploadNetworkArchive(t, handler, bad, "broken", 422)
	var previousID string
	for _, id := range []string{"transfer", "second-transfer"} {
		var imported ProjectArchiveImportResult
		if err := json.Unmarshal(uploadNetworkArchive(t, handler, archive.Bytes(), id, 201), &imported); err != nil {
			t.Fatal(err)
		}
		destID := imported.Project.ProjectID
		restored, err := dst.latestWorkflow(ctx, destID)
		if err != nil || restored.Status != workflowImported || restored.RunID == run.RunID ||
			!restored.Steps[4].NetworkResults || restored.Steps[4].Rerunnable || restored.Steps[4].ArtifactCount != 2 {
			t.Fatalf("lost read-only history: %+v, %v", restored, err)
		}
		endpoint := projectsPath + "/" + destID + "/workflow/" + restored.RunID + "/steps/baseline/artifacts"
		res := doTestJSON(t, handler, http.MethodGet, endpoint, nil)
		var page struct{ Items []workflowArtifactRecord }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Items) != 2 {
			t.Fatalf("invalid restored versions: %s", res.Body)
		}
		for i, v := range page.Items {
			if !v.NetworkResults || v.Current != (i == 0) || v.ArtifactID == run.Steps[4].ArtifactID {
				t.Fatalf("invalid restored measurement metadata: %+v", v)
			}
			for ext, original := range want {
				url := endpoint + "/" + v.ArtifactID + "/network." + ext
				dl := doTestJSON(t, handler, http.MethodGet, url, nil)
				if dl.Code != 200 || dl.Body.String() != original || dl.Header().Get("X-Source-Artifact-ID") != v.ArtifactID ||
					dl.Header().Get("X-Source-SHA256") != file.SHA256 {
					t.Fatalf("restored %s differs for version %d (HTTP %d)", ext, i, dl.Code)
				}
				if previousID != "" && doTestJSON(t, handler, http.MethodGet, strings.Replace(url, destID, previousID, 1), nil).Code != 404 {
					t.Fatal("measurement accessible from a different project")
				}
			}
		}
		uploadNetworkArchive(t, handler, archive.Bytes(), id, 200)
		previousID = destID
		archive.Reset()
		if _, err := dst.buildProjectArchive(ctx, destID, &archive); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("unexpected model use: %d", calls.Load())
	}
}

func TestProjectArchivePreservesSupersededBaseline(t *testing.T) {
	ctx := t.Context()
	store, projectID := transitionFixture(t, "complex_network")
	edges, err := store.saveWorkspaceDocument(ctx, projectID, "edges.csv", "", "a,b\nb,c\na,c\n")
	if err != nil {
		t.Fatal(err)
	}
	model, _ := startFixtureModelServer(t, func(int, []byte) (int, string) { return 200, "# Draft" })
	h := NewHandler(store, nil, HandlerConfig{Model: model})
	base := projectsPath + "/" + projectID + "/workflow"
	postWorkflowFixture(t, h, base, map[string]any{
		"requestId": "launch", "networkVersionId": edges.VersionID, "checkpoints": false, "throughStep": "baseline",
	}, http.StatusCreated)
	run := waitForSettledWorkflow(t, store, projectID, workflowRangeCompleted)
	if !run.Steps[4].NetworkResults {
		t.Fatal("expected current baseline")
	}
	postWorkflowFixture(t, h, base+"/rerun", map[string]any{
		"requestId": "repeat", "runId": run.RunID, "expectedRevision": run.Revision, "stepKey": "dataset",
	}, http.StatusAccepted)
	run = waitForSettledWorkflow(t, store, projectID, workflowRangeCompleted)
	if run.Steps[4].Status != workflowStepStale {
		t.Fatal("rerun did not supersede baseline")
	}
	var archive bytes.Buffer
	if _, err := store.buildProjectArchive(ctx, projectID, &archive); err != nil {
		t.Fatal(err)
	}
	dst, _ := transitionFixture(t, "complex_network")
	handler := NewHandler(dst, nil, HandlerConfig{})
	var imported ProjectArchiveImportResult
	if err := json.Unmarshal(uploadNetworkArchive(t, handler, archive.Bytes(), "restore", 201), &imported); err != nil {
		t.Fatal(err)
	}
	id := imported.Project.ProjectID
	restored, err := dst.latestWorkflow(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	step := restored.Steps[4]
	if step.Status != workflowStepStale || step.ArtifactCount != 1 || step.ArtifactID != "" || step.NetworkResults {
		t.Fatalf("superseded baseline became current during import: %+v", step)
	}
	path := projectsPath + "/" + id + "/workflow/" + restored.RunID + "/steps/baseline/artifacts"
	res := doTestJSON(t, handler, http.MethodGet, path, nil)
	var page struct{ Items []workflowArtifactRecord }
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Items) != 1 ||
		page.Items[0].Current || !page.Items[0].NetworkResults {
		t.Fatalf("missing historical baseline: %s", res.Body)
	}
}

func TestProjectArchiveNetworkValidation(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := NewHandler(store, nil, HandlerConfig{})
	raw := []byte("a,b,1\nb,c,2\nc,d,5\nd,e,6\ne,f,6\nf,a,9\n")
	opts := networkOptions{TimeColumn: 3, TimeBins: 3}
	result, err := netsci.Analyze(t.Context(), raw, false, opts, true)
	if err != nil {
		t.Fatal(err)
	}
	record, report := (networkTable{NetworkPath: "graph.csv", NetworkVersionID: "abc-123", NetworkSHA256: digestHex(raw), NetworkOptions: opts}).experiment(result)
	artifact := projectArchiveArtifact{RunID: "original", WorkflowKey: networkPaperWorkflow, StepKey: "baseline", Name: "complex-network-baseline.md", SHA256: digestHex([]byte(report)), Size: int64(len(report))}
	encode := func(v any) []byte {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	makeZip := func(a projectArchiveArtifact, data []byte) []byte {
		t.Helper()
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		put := func(name string, b []byte) {
			t.Helper()
			entry, err := w.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := entry.Write(b); err != nil {
				t.Fatal(err)
			}
		}
		if data != nil {
			a.NetworkResult = &archiveNetworkRef{SHA256: digestHex(data), Size: int64(len(data))}
			put("objects/"+a.NetworkResult.SHA256, data)
		}
		put("objects/"+a.SHA256, []byte(report))
		put(projectArchiveManifestName, encode(projectArchiveManifest{
			Version: projectArchiveFormatVersion, Project: projectArchiveProjectMeta{Title: "Graph", TemplateID: "complex_network"},
			Artifacts: []projectArchiveArtifact{a},
		}))
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	valid := encode(archiveNetworkSnapshot{artifact.SHA256, record})
	uploadNetworkArchive(t, handler, makeZip(artifact, valid), "", 200)
	if len(record.Null.Samples) != 100 {
		t.Fatal("invalid validation fixture")
	}
	for name, mutate := range map[string]func(*archiveNetworkSnapshot){
		"swapped-report":      func(s *archiveNetworkSnapshot) { s.ReportSHA256 = strings.Repeat("a", 64) },
		"invalid-digest":      func(s *archiveNetworkSnapshot) { s.Result.SHA256 = strings.Repeat("x", 64) },
		"zero-budget-divisor": func(s *archiveNetworkSnapshot) { s.Result.Removal[len(s.Result.Removal)-1].K = 0 },
		"negative-histogram":  func(s *archiveNetworkSnapshot) { s.Result.Null.Samples[1] = -1 },
		"subnormal":           func(s *archiveNetworkSnapshot) { s.Result.Null.Observed = math.SmallestNonzeroFloat64 },
		"oversized-sample":    func(s *archiveNetworkSnapshot) { s.Result.Null.Samples = make([]float64, 101) },
		"csv-formula":         func(s *archiveNetworkSnapshot) { s.Result.VersionID = "=A1" },
		"bad-bound":           func(s *archiveNetworkSnapshot) { s.Result.Profile.Snapshots[0].Start = "@A1" },
		"missing-events":      func(s *archiveNetworkSnapshot) { s.Result.Profile.Snapshots[0].Events = 0 },
		"html":                func(s *archiveNetworkSnapshot) { s.Result.Null.Reason = "<svg/>" },
		"bad-column":          func(s *archiveNetworkSnapshot) { s.Result.Options.WeightColumn = s.Result.Options.TimeColumn },
	} {
		t.Run(name, func(t *testing.T) {
			var changed archiveNetworkSnapshot
			if err := json.Unmarshal(valid, &changed); err != nil {
				t.Fatal(err)
			}
			mutate(&changed)
			// Object and ZIP hashes are correct. Reject unsafe *content*.
			body := makeZip(artifact, encode(changed))
			uploadNetworkArchive(t, handler, body, "", 422)
			uploadNetworkArchive(t, handler, body, name, 422)
		})
	}
	wrongStep := artifact
	wrongStep.StepKey = "question"
	uploadNetworkArchive(t, handler, makeZip(wrongStep, valid), "", 422)
	uploadNetworkArchive(t, handler, makeZip(artifact, append([]byte(`{"extra":1,`), valid[1:]...)), "", 422)
	uploadNetworkArchive(t, handler, makeZip(artifact, make([]byte, maxArchiveNetworkBytes+1)), "", 422)
	var count int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM projects").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid archive modified database: %d, %v", count, err)
	}
	var imported ProjectArchiveImportResult
	if err := json.Unmarshal(uploadNetworkArchive(t, handler, makeZip(artifact, nil), "legacy", 201), &imported); err != nil {
		t.Fatal(err)
	}
	legacy, err := store.latestWorkflow(t.Context(), imported.Project.ProjectID)
	if err != nil || legacy.Steps[4].NetworkResults || legacy.Steps[4].ArtifactID == "" {
		t.Fatalf("legacy archive should retain report without inventing measurements: %+v, %v", legacy, err)
	}
}

func TestProjectArchiveNetworkPreservesBoundaryCases(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edges string
		opts  networkOptions
	}{
		{"no-wedges", "a,b\n", networkOptions{}},
		{"no-swaps", "a,b\nb,c\nc,a\n", networkOptions{}},
		{"single-window", "a,b,2024-01-01\nb,c,2024-01-01\n", networkOptions{TimeColumn: 3}},
		{"empty-windows", "a,b,2024-01-01\nb,c,2025-01-02\n", networkOptions{TimeColumn: 3, TimeBins: 24}},
		{"extreme-rational-bounds", "a,b,-1e-999\nb,c,1e999\n", networkOptions{TimeColumn: 3, TimeBins: 23}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.edges)
			result, err := netsci.Analyze(t.Context(), raw, false, tc.opts, true)
			if err != nil {
				t.Fatal(err)
			}
			record, report := (networkTable{NetworkVersionID: "version", NetworkSHA256: digestHex(raw), NetworkOptions: tc.opts}).experiment(result)
			payload, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			hash := digestHex([]byte(report))
			data, err := archiveNetworkData(hash, string(payload))
			if err != nil {
				t.Fatal(err)
			}
			restored, err := decodeArchiveNetworkData(hash, data)
			if err != nil || restored != string(payload) {
				t.Fatalf("evidence changed on round trip: %v", err)
			}
		})
	}
}
