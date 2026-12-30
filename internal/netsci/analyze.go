// Package netsci analyzes UTF-8 edge lists and runs reproducible network
// experiments in memory. It does not read files or depend on the workbench.
package netsci

import "context"

func baselineEligible(nodes, edges int) bool {
	return nodes <= 20_000 && edges <= 100_000
}

// Analyze cleans the input and produces a profile and data card. A preview
// (withExperiment=false) never runs the random baselines. Full experiments
// use the same graph, options and direction throughout. Oversized graphs
// retain their profile and an explicit explanation of skipped experiments.
func Analyze(ctx context.Context, raw []byte, directed bool, opt Options, withExperiment bool) (Result, error) {
	g, err := parse(ctx, raw, directed, opt)
	if err != nil {
		return Result{}, err
	}
	result := Result{Profile: g.Profile, Card: g.card}
	if !withExperiment {
		return result, nil
	}
	if !g.BaselineEligible {
		result.Null.Reason = "图规模超限，未执行删边和零模型检验。"
		result.Report = "## 节点移除基线\n\n本图超过本地基线的规模上限（2 万个节点、10 万条有效边），已跳过移除实验。仅完成边表体检。\n\n" + result.Null.Reason
		return result, nil
	}
	baseline, err := nodeRemovalBaseline(ctx, g.adj, g.names, g.Largest)
	if err != nil {
		return Result{}, err
	}
	points, interventions, err := runEdgeIntervention(ctx, g.names, g.edges, directed, opt.WeightColumn > 0, opt.EdgeBudget)
	if err != nil {
		return Result{}, err
	}
	null, comparison, err := runNullModel(ctx, g.names, g.edges)
	if err != nil {
		return Result{}, err
	}
	result.Removal, result.Null = points, null
	result.Report = baseline + "\n\n" + interventions + "\n\n" + comparison
	return result, nil
}
