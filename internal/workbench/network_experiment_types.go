package workbench

type networkInputError string

func (e networkInputError) Error() string { return string(e) }

// Column numbers are one-based. Zero retains the original two-column interpretation.
type networkOptions struct {
	WeightColumn int `json:"weightColumn,omitempty"`
	TimeColumn   int `json:"timeColumn,omitempty"`
	TimeBins     int `json:"timeBins,omitempty"`
	EdgeBudget   int `json:"edgeBudget,omitempty"`
}

func (o networkOptions) bins() int {
	if o.TimeBins == 0 {
		return 6
	}
	return o.TimeBins
}

func (o networkOptions) validate() error {
	for _, col := range []int{o.WeightColumn, o.TimeColumn} {
		if col != 0 && (col < 3 || col > 64) {
			return networkInputError("权重列与时间列须在第 3 至 64 列之间。")
		}
	}
	if o.TimeColumn != 0 && o.TimeColumn == o.WeightColumn {
		return networkInputError("时间和权重不能使用同一列。")
	}
	if o.TimeColumn == 0 && o.TimeBins != 0 {
		return networkInputError("设置时间窗前请选择时间列。")
	}
	if o.bins() < 2 || o.bins() > 24 {
		return networkInputError("时间窗数须为 2 到 24 之间的整数。")
	}
	if o.EdgeBudget < 0 {
		return networkInputError("删边预算必须为正整数或留空。")
	}
	return nil
}

type networkEdge struct {
	U, V   int
	Weight float64
}

type networkSnapshot struct {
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

type networkSummary struct {
	TotalWeight float64           `json:"totalWeight"`
	MaxStrength float64           `json:"maxStrength"`
	Events      int               `json:"events"`
	Snapshots   []networkSnapshot `json:"snapshots,omitempty"`
}

type networkRemovalPoint struct {
	K                                int
	Degree, Weight, Random, RandomSD float64
}

type networkNullResult struct {
	Observed, Mean, SD float64
	Z, P               *float64
	Samples            []float64
	Reason             string
	Swaps, Proposals   int
}
