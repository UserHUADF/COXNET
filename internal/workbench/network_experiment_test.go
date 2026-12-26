package workbench

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestNetworkExperimentPreviewAndValidation(t *testing.T) {
	ctx := t.Context()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, _, err := store.createProject(ctx, createProjectInput{RequestID: "local", Title: "Graph", TemplateID: "complex_network"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.saveWorkspaceDocument(ctx, project.ProjectID, "data/graph.csv", "", "src,dst,w,t\nprivate-node,b,1,0\nb,private-node,3,2\nb,c,5,4\nc,d,2,1\n")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(store, nil, HandlerConfig{})
	base := projectsPath + "/" + project.ProjectID + "/workflow"
	path := base + "/network-profile/" + file.VersionID + "?directed=false"
	for _, query := range []string{"&timeColumn=x", "&weightColumn=-1", "&timeBins=4", "&timeColumn=3&weightColumn=3", "&edgeBudget=4"} {
		res := doTestJSON(t, handler, http.MethodGet, path+query, nil)
		if res.Code != 422 || !strings.Contains(res.Body.String(), "INVALID_NETWORK_INPUT") {
			t.Errorf("bad preview %s accepted: %d", query, res.Code)
		}
	}
	res := doTestJSON(t, handler, http.MethodGet, path+"&weightColumn=3&timeColumn=4&timeBins=2&edgeBudget=3", nil)
	var preview struct {
		TotalWeight, MaxStrength float64
		Events, Edges            int
		Snapshots                []struct{ Events, Edges int }
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &preview) != nil || preview.TotalWeight != 11 || preview.MaxStrength != 9 ||
		preview.Events != 4 || preview.Edges != 3 || len(preview.Snapshots) != 2 || preview.Snapshots[0].Events != 2 {
		t.Fatalf("wrong aggregate or boundary: %d %s", res.Code, res.Body)
	}
	payload := map[string]any{"networkVersionId": file.VersionID, "networkOptions": map[string]int{"weightColumn": 3, "timeColumn": 4, "timeBins": 2, "edgeBudget": 3}}
	res = doTestJSON(t, handler, http.MethodPost, base+"/network-experiment", payload)
	var result struct{ Markdown, SVG, CSV string }
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &result) != nil || strings.Contains(res.Body.String(), "private-node") {
		t.Fatalf("local experiment failed or leaked labels: %d %s", res.Code, res.Body)
	}
	for _, content := range []string{result.Markdown, result.SVG, result.CSV} {
		if !strings.Contains(content, file.SHA256) {
			t.Errorf("missing input fingerprint")
		}
	}
	if err := xml.Unmarshal([]byte(result.SVG), new(any)); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(result.CSV)).ReadAll()
	if err != nil || len(records) < 10 || !strings.Contains(result.CSV, "weight_lcc") || !strings.Contains(result.CSV, "snapshot") {
		t.Fatalf("missing numerical results: %v %s", err, result.CSV)
	}
	if repeat := doTestJSON(t, handler, http.MethodPost, base+"/network-experiment", payload); repeat.Body.String() != res.Body.String() {
		t.Fatal("non-deterministic experiment")
	}
	for _, uri := range []string{strings.Replace(base, project.ProjectID, "other", 1) + "/network-experiment", base + "/network-experiment"} {
		if uri == base+"/network-experiment" {
			payload["networkOptions"] = map[string]int{"edgeBudget": 4}
		}
		if got := doTestJSON(t, handler, http.MethodPost, uri, payload); got.Code != 422 {
			t.Fatalf("invalid experiment %d", got.Code)
		}
	}
	for i, options := range []map[string]int{{"weightColumn": 3}, {"timeColumn": 4}, {"edgeBudget": 1}} {
		bad := map[string]any{"requestId": fmt.Sprint(i), "networkOptions": options}
		if got := doTestJSON(t, handler, http.MethodPost, base, bad); got.Code != 422 || !strings.Contains(got.Body.String(), "INVALID_NETWORK_INPUT") {
			t.Fatalf("options without file: %d %s", got.Code, got.Body)
		}
	}
	var runs int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatalf("local test created a run %d %v", runs, err)
	}
}
