package workbench

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"

	"research-agent/internal/netsci"
)

// Enough for 24 pairs of exact rational timestamps (including extreme
// exponents), 11 curve points and 100 samples. No source graph or SVG.
const maxArchiveNetworkBytes = 256 << 10

type archiveNetworkRef struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type archiveNetworkSnapshot struct {
	ReportSHA256 string            `json:"reportSha256"`
	Result       networkExperiment `json:"result"`
}

type archiveNetworkTarget struct {
	reportSHA256 string
	shared       bool // Also referenced as an ordinary file, material or report.
}

func archiveNetworkData(reportSHA256, payload string) ([]byte, error) {
	var result networkExperiment
	if len(payload) > maxArchiveNetworkBytes || json.Unmarshal([]byte(payload), &result) != nil || !validArchiveNetworkResult(result) {
		return nil, fmt.Errorf("%w: invalid stored network measurements", errInvalidProjectArchive)
	}
	data, err := json.Marshal(archiveNetworkSnapshot{reportSHA256, result})
	if len(data) > maxArchiveNetworkBytes {
		return nil, errProjectArchiveTooLarge
	}
	return data, err
}

// Bind measurements to the exact report, including superseded attempts.
// An imported result is historical evidence. Its source version ID is printed
// in CSV only and is never used to look up files in another project.
func archiveNetworkObjects(manifest projectArchiveManifest, sizes map[string]int64) (map[string]archiveNetworkTarget, error) {
	targets := make(map[string]archiveNetworkTarget)
	networkRuns := make(map[string]bool)
	var total int64
	for _, a := range manifest.Artifacts {
		ref := a.NetworkResult
		if ref == nil {
			continue
		}
		if projectWorkflowKey(manifest.Project.TemplateID) != networkPaperWorkflow ||
			a.WorkflowKey != networkPaperWorkflow || a.StepKey != "baseline" ||
			a.Name != workflowArtifactFilename(networkPaperWorkflow, workflowStage{key: "baseline"}) ||
			!validRequestID(a.RunID) || !validObjectDigest(ref.SHA256) || ref.Size <= 0 || ref.Size > maxArchiveNetworkBytes {
			return nil, fmt.Errorf("%w: invalid network reference", errInvalidProjectArchive)
		}
		networkRuns[a.RunID] = true
		total += ref.Size
		if total > maxProjectArchiveExpandedBytes {
			return nil, errProjectArchiveTooLarge
		}
		size, shared := sizes[ref.SHA256]
		if shared && size != ref.Size {
			return nil, fmt.Errorf("%w: conflicting network object size", errInvalidProjectArchive)
		}
		if target, exists := targets[ref.SHA256]; exists {
			if target.reportSHA256 != a.SHA256 {
				return nil, fmt.Errorf("%w: conflicting network report", errInvalidProjectArchive)
			}
			continue
		}
		targets[ref.SHA256] = archiveNetworkTarget{a.SHA256, shared}
		sizes[ref.SHA256] = ref.Size
	}
	for _, a := range manifest.Artifacts {
		if networkRuns[a.RunID] && a.WorkflowKey != networkPaperWorkflow {
			return nil, fmt.Errorf("%w: mixed workflows in network run", errInvalidProjectArchive)
		}
	}
	return targets, nil
}

func decodeArchiveNetworkData(reportSHA256 string, data []byte) (string, error) {
	var snapshot archiveNetworkSnapshot
	if len(data) > maxArchiveNetworkBytes || json.Unmarshal(data, &snapshot) != nil ||
		snapshot.ReportSHA256 != reportSHA256 || !validArchiveNetworkResult(snapshot.Result) {
		return "", fmt.Errorf("%w: invalid network measurements", errInvalidProjectArchive)
	}
	// Only accept the typed encoding we export. Reject unknown/duplicate keys
	// and missing fields instead of silently filling them with zeroes.
	canonical, err := json.Marshal(snapshot)
	if err != nil || !bytes.Equal(canonical, data) {
		return "", fmt.Errorf("%w: invalid network encoding", errInvalidProjectArchive)
	}
	payload, err := json.Marshal(snapshot.Result)
	return string(payload), err
}

// The only free-form CSV cells are generated IDs, time bounds and skip notes.
// Keep their grammar narrow to exclude formulas, markup and control characters.
var (
	archiveVersionID   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
	archiveTimeBound   = regexp.MustCompile(`^-?([0-9]+([.][0-9]+|/[1-9][0-9]*)?|[0-9]{4,5}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]{1,9})?Z)$`)
	archiveNetworkNote = regexp.MustCompile(`^[\p{Han}][\p{Han}0-9 ，。]*$`)
)

func validArchiveNetworkResult(r networkExperiment) bool {
	p, opt := r.Profile, r.Options
	if !validObjectDigest(r.SHA256) || !archiveVersionID.MatchString(r.VersionID) ||
		opt.Validate() != nil || opt.EdgeBudget > p.Edges ||
		p.Nodes < 2 || p.Nodes > 200_000 || p.Largest < 2 || p.Largest > p.Nodes ||
		p.Rows <= 0 || p.Rows > 300_000 || p.Edges <= 0 || p.Edges > p.Events || p.Events > p.Rows ||
		p.Invalid < 0 || p.Invalid > p.Rows || p.Loops < 0 || p.Loops > p.Rows ||
		p.Duplicates != p.Events-p.Edges || p.Extra < 0 || p.Extra > p.Rows ||
		p.Events+p.Invalid+p.Loops != p.Rows || p.MaxStrength <= 0 || p.MaxStrength > p.TotalWeight ||
		p.BaselineEligible != (p.Nodes <= 20_000 && p.Edges <= 100_000) ||
		(opt.WeightColumn == 0 && p.TotalWeight != float64(p.Edges)) {
		return false
	}
	if !validArchiveSnapshots(p, opt) || !validArchiveNull(r.Null) {
		return false
	}
	if !p.BaselineEligible {
		return len(r.Removal) == 0 && r.Null.Proposals == 0
	}
	budget := opt.Budget(p.Edges)
	steps := min(10, budget)
	if len(r.Removal) != steps+1 {
		return false
	}
	for i, point := range r.Removal {
		if point.K != i*budget/steps || !unitFraction(point.Degree) || !unitFraction(point.Weight) ||
			!unitFraction(point.Random) || !unitFraction(point.RandomSD) ||
			(opt.WeightColumn == 0 && point.Weight != 0) {
			return false
		}
	}
	return true
}

func unitFraction(x float64) bool { return x >= 0 && x <= 1 }

func validArchiveSnapshots(p netsci.Profile, opt networkOptions) bool {
	if opt.TimeColumn == 0 {
		return len(p.Snapshots) == 0
	}
	if len(p.Snapshots) != 1 && len(p.Snapshots) != opt.Bins() {
		return false
	}
	var events, previous int
	for i, s := range p.Snapshots {
		if s.Index != i+1 || len(s.Start) > 4096 || len(s.End) > 4096 ||
			!archiveTimeBound.MatchString(s.Start) || !archiveTimeBound.MatchString(s.End) ||
			(i > 0 && s.Start != p.Snapshots[i-1].End) ||
			s.Events < 0 || s.Events > p.Events || s.Edges < 0 || s.Edges > min(s.Events, p.Edges) ||
			s.Nodes < 0 || s.Nodes > p.Nodes || s.Largest < 0 || s.Largest > s.Nodes ||
			s.Retained < 0 || s.Retained > min(previous, s.Edges) || s.Weight < 0 ||
			(s.Events == 0 && (s.Nodes != 0 || s.Weight != 0)) ||
			(s.Events > 0 && (s.Largest < 2 || s.Edges == 0 || s.Weight == 0)) {
			return false
		}
		events += s.Events
		previous = s.Edges
	}
	return events == p.Events
}

func validArchiveNull(n netsci.NullResult) bool {
	if len(n.Reason) > 256 || (n.Reason != "" && !archiveNetworkNote.MatchString(n.Reason)) ||
		n.Proposals < 0 || n.Proposals > 2_000_000 || n.Swaps < 0 || n.Swaps > 100*n.Proposals ||
		!unitFraction(n.Observed) || !unitFraction(n.Mean) || !unitFraction(n.SD) ||
		(n.Z == nil) != (n.P == nil) {
		return false
	}
	if len(n.Samples) == 0 {
		return n.Swaps == 0 && n.Z == nil && n.Reason != ""
	}
	if len(n.Samples) != 100 || n.Swaps == 0 {
		return false
	}
	// Verify aggregate statistics from the bounded sample. This also excludes
	// subnormal histogram ranges that cannot arise in the bounded experiment.
	var mean, m2 float64
	upper := 0
	for i, x := range n.Samples {
		if !unitFraction(x) || (x > 0 && x < 1e-12) {
			return false
		}
		if x >= n.Observed {
			upper++
		}
		delta := x - mean
		mean += delta / float64(i+1)
		m2 += delta * (x - mean)
	}
	// Do not require identical floating-point rounding across CPU architectures.
	if (n.Observed > 0 && n.Observed < 1e-12) || math.Abs(mean-n.Mean) > 1e-12 ||
		math.Abs(math.Sqrt(m2/99)-n.SD) > 1e-12 {
		return false
	}
	if n.SD == 0 {
		return n.Z == nil && n.Reason != ""
	}
	return n.Z != nil && n.Reason == "" && *n.Z == (n.Observed-n.Mean)/n.SD && *n.P == float64(upper+1)/101
}
