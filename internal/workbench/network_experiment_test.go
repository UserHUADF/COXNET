package workbench

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"research-agent/internal/netsci"
)

func TestNetworkExperimentStoredSeriesCompatibility(t *testing.T) {
	// Reproduce the checked-in example with the exact LF bytes used to create
	// its SHA-256, including on Windows checkouts with core.autocrlf enabled.
	raw, err := os.ReadFile("../../docs/assets/network-example.csv")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	table := networkTable{
		NetworkVersionID: "fixed", NetworkPath: "data/network-example.csv",
		NetworkSHA256: digestHex(raw), NetworkDirected: true,
		NetworkOptions: networkOptions{WeightColumn: 3, TimeColumn: 4, TimeBins: 6, EdgeBudget: 14},
	}
	result, err := netsci.Analyze(t.Context(), raw, table.NetworkDirected, table.NetworkOptions, true)
	if err != nil {
		t.Fatal(err)
	}
	experiment, report := table.experiment(result)
	if !strings.Contains(report, table.NetworkSHA256) || result.Profile.Events != 42 ||
		result.Profile.TotalWeight != 396 || result.Profile.Edges != 35 || result.Profile.Nodes != 15 {
		t.Fatal("example results differ from the published data card")
	}
	payload, err := json.Marshal(experiment)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(slices.Sorted(maps.Keys(fields)), ","); got != "Directed,Null,Options,Profile,Removal,SHA256,VersionID" {
		t.Fatalf("stored workflow measurement fields changed: %s", got)
	}
	var restored networkExperiment
	if err := json.Unmarshal(payload, &restored); err != nil {
		t.Fatal(err)
	}
	svg, err := os.ReadFile("../../docs/assets/network-example.svg")
	if err != nil {
		t.Fatal(err)
	}
	if restored.svg() != string(svg) || restored.csv() != experiment.csv() {
		t.Fatal("archived series cannot reproduce the example figure or numerical export")
	}
}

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
