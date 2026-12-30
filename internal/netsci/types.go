package netsci

import "errors"

// Options selects optional weight and time columns and the experiment budget.
// Column numbers are one-based. Zero retains the two-column interpretation.
type Options struct {
	WeightColumn int `json:"weightColumn,omitempty"`
	TimeColumn   int `json:"timeColumn,omitempty"`
	TimeBins     int `json:"timeBins,omitempty"`
	EdgeBudget   int `json:"edgeBudget,omitempty"`
}

// Bins returns the requested number of time windows, applying the default.
func (o Options) Bins() int {
	if o.TimeBins == 0 {
		return 6
	}
	return o.TimeBins
}

func defaultBudget(edges int) int {
	return max(1, edges/10)
}

// Budget returns the requested number of removals for the cleaned graph.
func (o Options) Budget(edges int) int {
	if o.EdgeBudget == 0 {
		return defaultBudget(edges)
	}
	return o.EdgeBudget
}

// Validate checks column selection and window settings. The caller must also
// compare an explicit removal budget to the cleaned graph's edge count.
func (o Options) Validate() error {
	for _, col := range []int{o.WeightColumn, o.TimeColumn} {
		if col != 0 && (col < 3 || col > 64) {
			return errors.New("权重列与时间列须在第 3 至 64 列之间。")
		}
	}
	if o.TimeColumn != 0 && o.TimeColumn == o.WeightColumn {
		return errors.New("时间和权重不能使用同一列。")
	}
	if o.TimeColumn == 0 && o.TimeBins != 0 {
		return errors.New("设置时间窗前请选择时间列。")
	}
	if o.Bins() < 2 || o.Bins() > 24 {
		return errors.New("时间窗数须为 2 到 24 之间的整数。")
	}
	if o.EdgeBudget < 0 {
		return errors.New("删边预算必须为正整数或留空。")
	}
	return nil
}

type edge struct {
	U, V   int
	Weight float64
}

// Snapshot describes active endpoints and unique edges in one time window.
type Snapshot struct {
	Index    int     `json:"index"`
	Start    string  `json:"start"`
	End      string  `json:"end"`
	Events   int     `json:"events"`
	Nodes    int     `json:"nodes"`
	Edges    int     `json:"edges"`
	Largest  int     `json:"largest"`
	Weight   float64 `json:"weight"`
	Retained int     `json:"retained"`
}

// Profile is the public, aggregate-only view of a cleaned edge list.
type Profile struct {
	TotalWeight      float64    `json:"totalWeight"`
	MaxStrength      float64    `json:"maxStrength"`
	Events           int        `json:"events"`
	Snapshots        []Snapshot `json:"snapshots,omitempty"`
	Nodes            int        `json:"nodes"`
	Edges            int        `json:"edges"`
	Rows             int        `json:"rows"`
	Header           bool       `json:"header"`
	Invalid          int        `json:"invalid"`
	Loops            int        `json:"loops"`
	Duplicates       int        `json:"duplicates"`
	Extra            int        `json:"extra"`
	Largest          int        `json:"largest"`
	BaselineEligible bool       `json:"baselineEligible"`
}

// RemovalPoint contains remaining largest-component fractions after K deletions.
type RemovalPoint struct {
	K                                int
	Degree, Weight, Random, RandomSD float64
}

// NullResult compares transitivity with a degree-preserving null model.
// Reason explains a missing z-score and p-value.
type NullResult struct {
	Observed, Mean, SD float64
	Z, P               *float64
	Samples            []float64
	Reason             string
	Swaps, Proposals   int
}

// Result stores only aggregate measurements. Card and Report are rendered
// separately from the numerical series, never serialized with them.
type Result struct {
	Profile Profile
	Removal []RemovalPoint
	Null    NullResult
	Card    string `json:"-"`
	Report  string `json:"-"`
}
