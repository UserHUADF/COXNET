package workbench

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Both the interactive experiment and the workflow use the same measured series.
// Only aggregate values leave the calculation. The file path is kept out of figures.
type networkExperiment struct {
	VersionID string
	SHA256    string
	Directed  bool
	Options   networkOptions
	Profile   networkProfile
	Removal   []networkRemovalPoint
	Null      networkNullResult
}

func (t networkTable) provenance(p networkProfile) string {
	k := networkBudget(t.NetworkOptions.EdgeBudget, p.Edges)
	return fmt.Sprintf("输入文件 %q · 版本 %s · SHA-256 %s\n\n删边预算 K = %d，按全时段聚合后的唯一边计费，每条边成本为 1。零模型检验针对无向简单投影的全局传递性。\n\n",
		t.NetworkPath, t.NetworkVersionID, t.NetworkSHA256, k)
}

func computeNetworkExperiment(ctx context.Context, table networkTable, p networkProfile) (networkExperiment, string, error) {
	o := table.NetworkOptions
	r := networkExperiment{VersionID: table.NetworkVersionID, SHA256: table.NetworkSHA256, Directed: table.NetworkDirected, Options: o, Profile: p}
	report := "# 网络鲁棒性基线与删边实验\n\n" + table.provenance(p) + p.baseline
	if !p.BaselineEligible {
		r.Null.Reason = "图规模超限，未执行删边和零模型检验。"
		return r, report + "\n\n" + r.Null.Reason, nil
	}
	points, interventions, err := runEdgeIntervention(ctx, p.names, p.edges, r.Directed, o.WeightColumn > 0, o.EdgeBudget)
	if err != nil {
		return networkExperiment{}, "", err
	}
	null, comparison, err := runNetworkNull(ctx, p.names, p.edges)
	if err != nil {
		return networkExperiment{}, "", err
	}
	r.Removal, r.Null = points, null
	return r, report + "\n\n" + interventions + "\n\n" + comparison, nil
}

// This explicit local action needs neither a model nor a workflow queue slot.
func (api workflows) networkExperiment(w http.ResponseWriter, req *http.Request) {
	var input struct {
		VersionID string         `json:"networkVersionId"`
		Directed  bool           `json:"networkDirected"`
		Options   networkOptions `json:"networkOptions"`
	}
	if !readJSON(w, req, &input, 4096) {
		return
	}
	ctx := req.Context()
	file, profile, err := api.store.validateNetworkFile(ctx, req.PathValue("id"), input.VersionID, input.Directed, input.Options, true)
	if err != nil {
		writeWorkflowError(w, "read network experiment input", err)
		return
	}
	table := networkTable{NetworkVersionID: file.VersionID, NetworkPath: file.Path, NetworkSHA256: file.SHA256, NetworkDirected: input.Directed, NetworkOptions: input.Options}
	result, report, err := computeNetworkExperiment(ctx, table, profile)
	if err != nil {
		writeWorkflowError(w, "run network experiment", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"markdown": report + "\n\n" + profile.card,
		"svg":      result.svg(), "csv": result.csv(),
	})
}

func (api workflows) networkExport(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		project, run, artifact := req.PathValue("id"), req.PathValue("runId"), req.PathValue("artifactId")
		ctx := req.Context()
		step, _, err := workflowArtifactStep(ctx, api.store.db, project, run, "baseline")
		if err != nil {
			writeWorkflowArtifactError(w, err)
			return
		}
		var raw string
		err = api.store.db.QueryRowContext(ctx, `SELECT t.workflow_topic_data FROM tasks t
			JOIN workflow_runs w ON t.workflow_run_id = w.run_id AND t.project_id = w.project_id
			WHERE w.workflow_key = ? AND t.project_id = ? AND t.workflow_run_id = ? AND t.workflow_step = ?
			AND t.task_id = ? AND t.status = 'SUCCEEDED' AND t.workflow_topic_data <> ''`,
			networkPaperWorkflow, project, run, step, artifact).Scan(&raw)
		if err != nil {
			writeWorkflowArtifactError(w, err)
			return
		}
		var result networkExperiment
		if err := json.Unmarshal([]byte(raw), &result); err != nil || len(result.SHA256) != 64 {
			writeError(w, http.StatusUnprocessableEntity, "INVALID_ARTIFACT", "该版本的实验记录不完整。")
			return
		}
		w.Header().Set("X-Source-Artifact-ID", artifact)
		w.Header().Set("X-Source-SHA256", result.SHA256)
		name := "network-" + result.SHA256[:12]
		if format == "csv" {
			writeTextAttachment(w, req, name+".csv", "text/csv; charset=utf-8", result.csv())
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
		writeTextAttachment(w, req, name+".svg", "image/svg+xml; charset=utf-8", result.svg())
	}
}

func (r networkExperiment) csv() string {
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"series", "index", "window_start", "window_end", "metric", "value", "input_version", "input_sha256"})
	row := func(series, index, start, end, metric string, value any) {
		_ = w.Write([]string{series, index, start, end, metric, fmt.Sprint(value), r.VersionID, r.SHA256})
	}
	summary := func(metric string, value any) { row("graph", "", "", "", metric, value) }
	p := r.Profile
	summary("directed", r.Directed)
	summary("weight_column", r.Options.WeightColumn)
	summary("time_column", r.Options.TimeColumn)
	if r.Options.TimeColumn > 0 {
		summary("requested_bins", r.Options.bins())
		summary("actual_bins", len(p.Snapshots))
	}
	summary("edge_budget", networkBudget(r.Options.EdgeBudget, p.Edges))
	summary("data_rows", p.Rows)
	summary("missing_endpoints", p.Invalid)
	summary("self_loops", p.Loops)
	summary("duplicates", p.Duplicates)
	summary("nodes", p.Nodes)
	summary("edges", p.Edges)
	summary("events", p.Events)
	summary("largest_component", p.Largest)
	summary("total_weight", p.TotalWeight)
	summary("max_strength", p.MaxStrength)
	for _, s := range p.Snapshots {
		add := func(key string, value any) { row("snapshot", strconv.Itoa(s.Index), s.Start, s.End, key, value) }
		add("events", s.Events)
		add("active_nodes", s.Nodes)
		add("edges", s.Edges)
		add("largest_component", s.Largest)
		add("total_weight", s.Weight)
		if s.Index > 1 {
			add("retained_edges", s.Retained)
		}
	}
	for _, point := range r.Removal {
		add := func(key string, value float64) { row("edge_removal", strconv.Itoa(point.K), "", "", key, value) }
		add("degree_lcc", point.Degree)
		if r.Options.WeightColumn > 0 {
			add("weight_lcc", point.Weight)
		}
		add("random_lcc_mean", point.Random)
		add("random_lcc_sd", point.RandomSD)
	}
	n := r.Null
	null := func(key string, value any) { row("degree_preserving", "", "", "", key, value) }
	if n.Reason != "" {
		null("note", n.Reason)
	}
	if n.Proposals > 0 {
		null("observed_transitivity", n.Observed)
		null("proposals_per_chain", n.Proposals)
		null("accepted_swaps", n.Swaps)
	}
	if len(n.Samples) > 0 {
		null("mean", n.Mean)
		null("sd", n.SD)
		if n.Z != nil && n.P != nil {
			null("z", *n.Z)
			null("p_upper", *n.P)
		}
		for i, v := range n.Samples {
			row("null_sample", strconv.Itoa(i+1), "", "", "transitivity", v)
		}
	}
	w.Flush()
	return buf.String()
}
