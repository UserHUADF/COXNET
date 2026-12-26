package workbench

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

//go:embed prompts/network_paper.md
var networkPaperPrompt string

func networkPaperStages() []workflowStage {
	model := func(key, title, task string, checkpoint bool) workflowStage {
		return workflowStage{
			key: key, title: title, checkpoint: checkpoint, acceptMarkdown: true,
			prompt: networkPaperPrompt + "\n\n## " + title + "\n\n" + task,
		}
	}
	const fullPaper = "交付完整论文 Markdown，一级标题仅写题名，二级标题依次组织摘要与关键词、引言、相关工作、方法、结果或理论分析、讨论、局限、结论、AI 使用披露和参考文献。英文稿使用对应英文标题。摘要说明问题、方法、最有依据的发现和适用条件。参考文献逐条对应正文引用，仅列已核验元数据。披露实际使用情况，未知项留待作者核对。"
	return []workflowStage{
		{key: "dataset", title: "网络数据体检"},
		model("question", "界定问题与研究假设",
			"结合项目要求和数据卡，界定研究对象与具体场景，说明现有分析会造成的判断偏差。提出一个主问题和可证伪的假设，逐条列出观测量、目标量、可用信息、失败判据与反例。仅有理论材料时明确假设空间、待证命题和边界情形。", false),
		model("literature", "文献对照与创新定位",
			"按研究问题与机制组织固定来源。逐项比较网络表示、假设、方法、数据、评价标准和适用条件，指出最接近的工作、尚未解释的现象及可检验增量。区分证据不足与研究空白。来源不足时列出中英文检索词、纳入排除标准和需核实的问题。", false),
		model("protocol", "构网与实验方案",
			"提交可复算方案与待确认清单。锁定节点、边、方向、权重、时间窗、去重、自环、孤立点、图层或高阶关系的处理。列出三种可能推翻假设的解释，并为每条假设指定强基线、零模型保留量与打乱量、样本量、种子计划、消融、独立评价指标和不确定性估计。\n"+
				"只展开适用分支。固定预算干预应统一候选域、成本、预算、并列规则和重算策略。时序网络区分拓扑重连与时间打乱。社团检验考察分辨率和重复初始化。图学习说明切分、负采样和测试边隔离。动力学说明初值、更新、参数扫描和有限尺寸检验。理论工作说明证明路线与最小反例。标明尚未执行的项目。", true),
		{key: "baseline", title: "网络鲁棒性基线"},
		model("analysis", "结果分析与主张核对",
			"逐条将方案与实际输入核对，说明每组结果能否回答原问题。核查指标方向、分母、配对样本、排除行和不确定性，保留无效与反向结果。分别标识描述统计、内置基线、独立实验、推导和未执行项。输出七列 Markdown 账本，按 Claim ID、核心主张、支撑证据与版本、数值与不确定性、适用边界与反例、对应图表或章节、状态排列。状态用已证、部分成立、待证或已推翻。已证项必须可追溯。", false),
		model("outline", "论文大纲与图表规划",
			"从能成立的贡献倒推题名与论证链。为各节列出问题、证据编号、关键公式、篇幅与承接关系。每幅图表只安排一个论证任务，列出数据来源、轴与单位、误差口径和正文位置，缺失材料明确标注。列出写作前需要确认的结论边界与取舍。", true),
		model("introduction", "引言与相关工作",
			"按大纲交付可直接入稿的引言与相关工作。从领域挑战和实际后果切入，解释网络结构怎样影响目标量，剖析最近邻工作的具体假设及不足，再说明本研究如何检验和改进。每项贡献须有后文证据对应，正文就近引用。", false),
		model("methods", "网络模型与研究方法",
			"写出方法正文，定义图、映射、变量、目标函数与约束，统一符号。交代数据来源和版本、构网规则、推导条件、关键算法或伪代码、复杂度和复现实验步骤。明确零模型、基线及分割策略。区分已执行方法和计划。", false),
		model("results", "结果与验证",
			"按假设撰写结果或理论分析正文，给出可核查的推导、数值和必要的 Markdown 表格。用独立指标比较基线，报告适用的稳健性、敏感性、消融、统计不确定性与反例。分清实测和待验证内容，缺数据时列出完成验证所需的输入与判据。题注连续编号，正文引用相应图表。", false),
		model("discussion", "讨论、局限与结论",
			"完成讨论、局限与结论三个章节。解释结果与原机制假设的关系，比较替代解释，区分样本内观察和外推条件。说明采样、网络表示、规模和参数如何限制结论。逐项回答研究问题，保留负结果，明确下一项可证伪检验。", false),
		model("draft", "汇编论文初稿",
			"整合大纲和已写各节，消除重复段落和符号漂移，统一图表编号与引文。最后根据正文实证或推导拟定题名、摘要和关键词。"+fullPaper, false),
		model("review", "方法与证据审稿",
			"审查初稿并分别给出方法统计和红队证伪两组意见。逐项核查构网口径、公式、对照公平性、零模型与统计检验、数据泄漏、图文数值和结论强度。将关键数字与固定证据逐一比对。对幂律声明检查下限估计、拟合优度及备选分布似然比。每条意见列严重度、位置、原文、证据、具体改法和复验条件，区分必须补实验与可由推导或收窄结论解决的问题。", false),
		model("manuscript", "修订完整论文",
			"逐条处理审稿意见，修正与证据冲突的内容，统一标题、摘要、正文、图表及结论。不得把审稿建议当成已完成的实验。仍缺证据的断言须删除、收窄或明确标注。仅输出修订后的全文，不附审稿对话或修改日志。"+fullPaper, false),
		{key: "check", title: "复杂网络论文交付核对"},
	}
}

var (
	networkReferencesHeading = regexp.MustCompile(`(?m)^#{1,6}[ \t]+[0-9.、 \t]*(参考文献|references|bibliography)[ \t#]*\r?$`)
	networkResultsHeading    = regexp.MustCompile(`(?m)^#{2,6}[ \t]+.*(结果|理论分析|主要定理|results|findings|theoretical analysis|theorems)`)
	networkDiscussionHeading = regexp.MustCompile(`(?m)^#{2,6}[ \t]+.*(讨论|discussion)`)
	networkCitationMarker    = regexp.MustCompile(`(?i)\[\s*(?:-?@|cite\s*:)|\[[^\[\]\n]*\s-?@[a-z0-9]|\\cite[pt]?\b`)
)

// Apply the final paper checker's citation syntax to generated and imported steps alike.
func checkNetworkCitations(markdown string, sources []reviewSource) error {
	clean := stripMarkdownCode(markdown)
	allowed := make(map[string]bool, len(sources))
	for _, source := range sources {
		allowed[source.Key] = true
	}
	for _, key := range extractCitationKeysFromLine(clean) {
		if !allowed[key] {
			return errors.New("阶段内容引用了本轮来源清单之外的文献键。")
		}
	}
	// A remaining citation marker was not parsed, so its keys were never checked.
	for _, pattern := range []*regexp.Regexp{citeBracketAtPattern, citeColonPattern, citeLatexPattern} {
		clean = pattern.ReplaceAllString(clean, "#") // Never form a valid outer group from nested citations.
	}
	if networkCitationMarker.MatchString(clean) {
		return errors.New(`引用格式无法核验。请使用本轮文献键，按 [@ref-a; @ref-b]、[cite:ref-a,ref-b] 或 \cite{ref-a,ref-b} 引用，页码写在引用外。`)
	}
	return nil
}

func networkPaperCheck(manuscript string, sources []reviewSource, hasDataset, hasExperiment bool) string {
	keys := make(map[string]bool, len(sources))
	for _, source := range sources {
		keys[source.Key] = true
	}
	report := paperCheckDetailed(manuscript, "final", keys)
	prose := strings.ToLower(stripMarkdownCode(manuscript))
	refs := networkReferencesHeading.FindStringIndex(prose)
	if refs != nil {
		prose = prose[:refs[0]]
	}
	has := func(terms ...string) bool {
		for _, term := range terms {
			if strings.Contains(prose, term) {
				return true
			}
		}
		return false
	}
	var issues []string
	if !strings.HasPrefix(strings.TrimSpace(prose), "# ") || !has("关键词", "keywords", "key words") {
		issues = append(issues, "请核对一级题名和摘要关键词。")
	}
	if !networkResultsHeading.MatchString(prose) || !networkDiscussionHeading.MatchString(prose) {
		issues = append(issues, "请核对结果或理论分析、讨论的章节标题。")
	}
	if refs == nil || len(sources) == 0 || len(extractCitationKeysFromLine(prose)) == 0 {
		issues = append(issues, "请补齐本轮已核验来源、正文引用与参考文献章节，并逐条核对。")
	}
	if !has("节点", "顶点", "node", "vertex", "vertices") || !has("边", "关系", "edge", "link") {
		issues = append(issues, "请说明节点和边分别代表的对象与关系。")
	}
	if hasDataset && (!has("有向", "无向", "directed") || !has("加权", "无权", "权重", "weighted")) {
		issues = append(issues, "请说明边的方向和权重处理，并核对数据卡中的图规模与版本。")
	}
	if has("显著高于", "显著低于", "显著优于", "统计显著", "statistically significant", "significantly higher", "significantly lower") &&
		!has("零模型", "置换检验", "置信区间", "null model", "permutation test", "confidence interval") {
		issues = append(issues, "涉及显著性比较时请交代检验方法、零模型的保留量或置信区间的估计方式。")
	}
	if has("幂律", "无标度", "power law", "power-law", "scale-free") &&
		(!has("下限", "下界", "xmin", "x_min", "x_{min}") || !has("拟合优度", "ks 检验", "ks test", "goodness of fit", "goodness-of-fit") || !has("似然比", "likelihood ratio", "likelihood-ratio")) {
		issues = append(issues, "涉及幂律时请核对拟合下限、拟合优度与备选分布的似然比检验。")
	}
	if has("链路预测", "链接预测", "link prediction") &&
		(!has("负采样", "负样本", "negative sampl") || !has("切分", "划分", "split")) {
		issues = append(issues, "请说明链路预测的训练测试切分、负采样和防止测试边泄漏的措施。")
	}
	if has("固定预算", "有限预算", "fixed budget", "fixed-budget", "limited budget") &&
		(!has("基线", "对照", "baseline") || !has("独立评", "独立检验", "independent evaluat", "held-out")) {
		issues = append(issues, "请核对同一预算下的基线、候选域、成本与独立评价指标。")
	}
	if has("蒙特卡洛", "monte carlo", "随机仿真", "stochastic simulation") &&
		(!has("种子", "seed") || !has("重复", "独立运行", "replicat", "repetition", "runs", "trials")) {
		issues = append(issues, "请记录随机种子和独立重复次数，核对统计不确定性。")
	}

	var out strings.Builder
	out.WriteString("# 复杂网络论文交付核对\n\n")
	for _, d := range report.Diagnostics {
		if d.Severity == "error" {
			issues = append(issues, "请按下方结构报告中的错误行号修订。")
			break
		}
	}
	if len(issues) > 0 {
		out.WriteString("**未验收**。以下项目需核对或补证。\n\n")
		for _, issue := range issues {
			fmt.Fprintf(&out, "- %s\n", issue)
		}
	} else {
		out.WriteString("**仍需人工复核**。请逐项对照数据版本、原始回执、推导和审稿意见。\n")
	}
	out.WriteString("\n## 本轮证据边界\n\n")
	if !hasDataset {
		out.WriteString("- 未绑定边表。如涉及实证构网，请补充数据版本及清洗规则。\n")
	}
	if !hasExperiment {
		out.WriteString("- 未绑定配对实验回执。请按本轮数据卡与实际完成的实验核对结论。度保持零模型仅检验无向投影的全局传递性。\n")
	}
	out.WriteString("- 本检查按标题、关键词和文献键定位问题。理论结论请核验推导与反例，实证结论请核验零模型、显著性和适用范围。\n\n")
	out.WriteString("#" + report.Markdown)
	return out.String()
}
