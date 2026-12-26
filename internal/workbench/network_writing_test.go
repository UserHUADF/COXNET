package workbench

import (
	"slices"
	"strings"
	"testing"
)

func TestNetworkWritingStages(t *testing.T) {
	var keys, checkpoints []string
	for _, stage := range networkPaperStages() {
		keys = append(keys, stage.key)
		if stage.checkpoint {
			checkpoints = append(checkpoints, stage.key)
		}
		local := stage.key == "dataset" || stage.key == "baseline" || stage.key == "check"
		if local != (stage.prompt == "") || local == stage.acceptMarkdown || stage.optional {
			t.Errorf("invalid execution and acceptance settings for %s", stage.key)
		}
		if !local && (!strings.Contains(stage.prompt, "[@ref-") || !strings.Contains(stage.prompt, "TODO")) {
			t.Errorf("missing source or evidence constraints for %s", stage.key)
		}
	}
	if !slices.Equal(keys, strings.Fields("dataset question literature protocol baseline analysis outline introduction methods results discussion draft review manuscript check")) ||
		!slices.Equal(checkpoints, []string{"protocol", "outline"}) {
		t.Fatalf("unexpected stages %v or checkpoints %v", keys, checkpoints)
	}
}

func TestNetworkWritingFrozenCitations(t *testing.T) {
	sources := []reviewSource{{Key: "ref-a"}, {Key: "ref-b"}}
	for _, input := range []string{"[@ref-a; @new]", "[cite:ref-a,new]", `\cite{ref-a,new}`, "[@new]"} {
		if err := checkNetworkCitations(input, sources); err == nil {
			t.Errorf("accepted an unfrozen citation in %q", input)
		}
	}
	for _, input := range []string{
		"[@ref-a, @new]", "[@new, p. 3]", "[ @new ]", "[cite:ref-a, bad key]", `\citep[p. 3]{new}`,
		"[@ref-a] and [@new, p. 3]", "[cite: ref-a]", `\citet{ref-a, bad key}`,
		"[see @new, p. 3]", "[cite:ref-a,[@ref-b]new]",
	} {
		if err := checkNetworkCitations(input, sources); err == nil || !strings.Contains(err.Error(), "[@") {
			t.Errorf("expected citation format guidance for %q, got %v", input, err)
		}
	}
	for _, input := range []string{
		"[@ref-a; @ref-b] and [@ref-a;@ref-b] and `[@example]`",
		`[cite:ref-a, ref-b] \cite{ref-a} \citep{ref-b} \citet{ref-a,ref-b}`,
		"Email [author@example.org](mailto:author@example.org), interval [0, 1], [Figure 2].",
		"Example `[@new, p. 3]`\n~~~latex\n\\citep[p. 3]{new}\n[cite: bad key]\n~~~",
	} {
		if err := checkNetworkCitations(input, sources); err != nil {
			t.Errorf("unexpected citation error in %q: %v", input, err)
		}
	}
}

func TestNetworkWritingCheckMissingEvidence(t *testing.T) {
	paper := "# 关键关系研究\n## 引言\n待补 [@unknown]\n## 方法\n按固定预算筛选边。\n## 结果\n网络服从幂律。\n"
	report := networkPaperCheck(paper, nil, false, false)
	for _, want := range []string{"未验收", "未绑定边表", "未绑定配对实验", "未登记引用键", "unknown", "placeholder", "似然比", "独立评价"} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in %s", want, report)
		}
	}
}

func TestNetworkWritingCheckEmpiricalClaims(t *testing.T) {
	paper := "# 拓扑统计\n## 方法\n使用蒙特卡洛模拟。\n网络模体频次显著高于随机水平。\n## 参考文献\n方法汇总"
	report := networkPaperCheck(paper, nil, true, true)
	for _, want := range []string{"结果或理论分析", "讨论", "方向和权重", "随机种子", "零模型的保留量"} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in %s", want, report)
		}
	}
}

func TestNetworkWritingCheckEnglish(t *testing.T) {
	const article = "# Link prediction\n## Abstract\nKeywords: graph learning\n## Introduction\nWe predict links [@ref-a].\n" +
		"## Methods\nNodes are authors. Edges represent coauthorship. The graph is undirected and unweighted.\n" +
		"## Results\nWe report a comparison.\n## Discussion\n## Limitations\n## Conclusion\n## AI Use Disclosure\n"
	const refs = "\n## References\nA paper on power laws and Monte Carlo simulation."
	sources := []reviewSource{{Key: "ref-a"}}
	report := networkPaperCheck(article+"\n~~~\nnegative sampling, train/test split, power law\n~~~"+refs, sources, true, true)
	if !strings.Contains(report, "已匹配文献键：ref-a") || !strings.Contains(report, "负采样") ||
		strings.Contains(report, "似然比") || strings.Contains(report, "未绑定") {
		t.Fatalf("expected graph learning warning without treating references and code as evidence: %s", report)
	}
	report = networkPaperCheck(article+"\nWe used a temporal split and negative sampling."+refs, sources, true, true)
	if strings.Contains(report, "负采样") || strings.Contains(report, "未验收") || !strings.Contains(report, "人工复核") {
		t.Fatalf("unexpected result for a documented split: %s", report)
	}
}
