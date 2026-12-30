package workbench

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	fullResearchWorkflow      = "full-research-v1"
	chinesePaperWorkflow      = "chinese-paper-v1"
	humanitiesPaperWorkflow   = "humanities-paper-v1"
	thesisWorkflow            = "thesis-v1"
	existingMaterialsWorkflow = "existing-materials-v1"
	marketResearchWorkflow    = "market-research-v1"
	mathModelingWorkflow      = "math-modeling-v1"
	bigDataContestWorkflow    = "big-data-contest-v1"
)

//go:embed prompts/expanded_stage.md
var expandedStagePrompt string

//go:embed prompts/expanded_manuscript.md
var expandedManuscriptPrompt string

//go:embed prompts/market_research_questionnaire.md
var marketResearchQuestionnairePrompt string

//go:embed prompts/market_research_analysis.md
var marketResearchAnalysisPrompt string

//go:embed prompts/math_modeling_analysis.md
var mathModelingAnalysisPrompt string

//go:embed prompts/math_modeling_solve.md
var mathModelingSolvePrompt string

//go:embed prompts/math_modeling_paper.md
var mathModelingPaperPrompt string

//go:embed prompts/big_data_contest.md
var bigDataContestPrompt string

func isExpandedWorkflow(key string) bool {
	switch key {
	case fullResearchWorkflow, chinesePaperWorkflow, humanitiesPaperWorkflow, thesisWorkflow,
		existingMaterialsWorkflow, marketResearchWorkflow, mathModelingWorkflow, bigDataContestWorkflow:
		return true
	default:
		return false
	}
}

func expandedWorkflowUsesLiterature(key string) bool {
	switch key {
	case fullResearchWorkflow, networkPaperWorkflow, chinesePaperWorkflow, humanitiesPaperWorkflow, thesisWorkflow, existingMaterialsWorkflow:
		return true
	default:
		return false
	}
}

func expandedWorkflowStages(key string) []workflowStage {
	switch key {
	case fullResearchWorkflow:
		return []workflowStage{
			{key: "boundary", title: "研究边界", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "literature", title: "文献与候选", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "contract", title: "选题与研究契约", prompt: expandedStagePrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"boundary", "literature"}},
			{key: "experiment", title: "实验与验证计划", prompt: expandedStagePrompt, acceptMarkdown: true, dependsOn: []string{"contract"}},
			{key: "manuscript", title: "结果整理与论文撰写", prompt: expandedManuscriptPrompt, acceptMarkdown: true, dependsOn: []string{"experiment"}},
			{key: "check", title: "交付核对", optional: true, dependsOn: []string{"manuscript"}},
		}
	case chinesePaperWorkflow:
		return []workflowStage{
			{key: "scope", title: "文体与研究范围", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "outline", title: "中文大纲", prompt: expandedStagePrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"scope"}},
			{key: "manuscript", title: "正文撰写", prompt: expandedManuscriptPrompt, acceptMarkdown: true, dependsOn: []string{"outline"}},
			{key: "check", title: "稿件结构核对", optional: true, dependsOn: []string{"manuscript"}},
		}
	case humanitiesPaperWorkflow:
		return []workflowStage{
			{key: "context", title: "议题与文献脉络", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "outline", title: "论证大纲", prompt: expandedStagePrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"context"}},
			{key: "manuscript", title: "章节写作", prompt: expandedManuscriptPrompt, acceptMarkdown: true, dependsOn: []string{"outline"}},
			{key: "check", title: "引注与结构核对", optional: true, dependsOn: []string{"manuscript"}},
		}
	case thesisWorkflow:
		return []workflowStage{
			{key: "spec", title: "学位规格与框架", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "outline", title: "目录与文献规划", prompt: expandedStagePrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"spec"}},
			{key: "manuscript", title: "主体章节撰写", prompt: expandedManuscriptPrompt, acceptMarkdown: true, dependsOn: []string{"outline"}},
			{key: "check", title: "摘要与交付核对", optional: true, dependsOn: []string{"manuscript"}},
		}
	case existingMaterialsWorkflow:
		return []workflowStage{
			{key: "inventory", title: "材料清点与缺口识别", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "plan", title: "成稿规划", prompt: expandedStagePrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"inventory"}},
			{key: "manuscript", title: "整合撰写", prompt: expandedManuscriptPrompt, acceptMarkdown: true, dependsOn: []string{"plan"}},
			{key: "check", title: "交付核对", optional: true, dependsOn: []string{"manuscript"}},
		}
	case marketResearchWorkflow:
		return []workflowStage{
			{key: "design", title: "调研目标与样本计划", prompt: expandedStagePrompt, acceptMarkdown: true},
			{key: "questionnaire", title: "问卷与编码设计", prompt: marketResearchQuestionnairePrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"design"}},
			{key: "analysis", title: "数据清洗与统计解读", prompt: marketResearchAnalysisPrompt, acceptMarkdown: true, dependsOn: []string{"questionnaire"}},
			{key: "manuscript", title: "调研报告与附录", prompt: expandedManuscriptPrompt, acceptMarkdown: true, optional: true, dependsOn: []string{"questionnaire", "analysis"}},
		}
	case mathModelingWorkflow:
		return []workflowStage{
			{key: "analysis", title: "题意与数据剖析", prompt: mathModelingAnalysisPrompt, acceptMarkdown: true},
			{key: "decomposition", title: "问题拆解与假设", prompt: mathModelingAnalysisPrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"analysis"}},
			{key: "modeling", title: "模型构建与求解验证", prompt: mathModelingSolvePrompt, acceptMarkdown: true, dependsOn: []string{"decomposition"}},
			{key: "manuscript", title: "竞赛论文与摘要核对", prompt: mathModelingPaperPrompt, acceptMarkdown: true, optional: true, dependsOn: []string{"decomposition", "modeling"}},
		}
	case bigDataContestWorkflow:
		return []workflowStage{
			{key: "eda", title: "赛题与数据探索", prompt: bigDataContestPrompt, acceptMarkdown: true},
			{key: "baseline", title: "特征与基线方案", prompt: bigDataContestPrompt, checkpoint: true, acceptMarkdown: true, dependsOn: []string{"eda"}},
			{key: "iteration", title: "模型迭代与消融验证", prompt: bigDataContestPrompt, acceptMarkdown: true, dependsOn: []string{"baseline"}},
			{key: "manuscript", title: "竞赛报告与代码核对", prompt: bigDataContestPrompt, acceptMarkdown: true, optional: true, dependsOn: []string{"baseline", "iteration"}},
		}
	default:
		return nil
	}
}

func (s *Store) generateExpandedWorkflowStep(ctx context.Context, w *workflowExecution) (taskResult, error) {
	if w.stage.key == "check" {
		_, manuscript, err := s.workflowArtifact(ctx, w.project.ProjectID, w.task.workflowRunID, "manuscript")
		if err != nil {
			return taskResult{}, err
		}
		return taskResult{markdown: expandedDeliveryCheck(w.key, manuscript)}, nil
	}

	input := w.input
	usesLiterature := workflowUsesLiterature(w.key)
	if usesLiterature {
		input += w.literatureContext()
	}
	var contest *mathModelingContest
	if w.key == mathModelingWorkflow {
		contestID := w.cfg.ContestID
		if contestID == "" {
			contestID = defaultMathModelingContestID
		}
		if matched, ok := mathModelingContestFor(contestID); ok {
			contest = &matched
		}
	}
	if contest != nil {
		if encoded, err := json.Marshal(contest); err == nil {
			input += "\n\n本轮数学建模竞赛规格（JSON）：\n" + string(encoded)
		}
	}
	if w.options != "" && w.options != "{}" {
		input += "\n\n本轮工作流配置（JSON）：\n" + w.options
	}
	previous, err := s.workflowContext(ctx, w.task, w.stages, 0)
	if err != nil {
		return taskResult{}, err
	}
	markdown, err := streamTaskMarkdown(ctx, w.model, w.stage.prompt, input+previous)
	if err != nil {
		return taskResult{}, err
	}
	if usesLiterature {
		if invalid := checkWorkflowCitations(markdown, w.sources, false); invalid != nil {
			return taskResult{}, workflowOutputError{invalid}
		}
	}
	if w.key == mathModelingWorkflow && w.stage.key == "manuscript" && contest != nil {
		var checklist strings.Builder
		checklist.WriteString("\n\n## 赛事交付核对清单\n\n")
		fmt.Fprintf(&checklist, "- 目标赛事：%s（规则年份 %d，校验日期 %s）\n", contest.Name, contest.RuleYear, contest.VerifiedAt)
		langLabel := "中文"
		if contest.Language == "en" {
			langLabel = "英文"
		}
		fmt.Fprintf(&checklist, "- 默认写作语言：%s\n", langLabel)
		for _, reminder := range contest.Reminders {
			fmt.Fprintf(&checklist, "- 交付提醒：%s\n", reminder)
		}
		markdown += checklist.String()
	}
	return taskResult{markdown: markdown}, nil
}

func expandedDeliveryCheck(key, manuscript string) string {
	report := paperCheck(manuscript)
	var extra string
	switch key {
	case fullResearchWorkflow:
		extra = "\n## 科研全流程交付要点\n\n- 请复核研究契约与实验验证计划中的关键假设、指标及限制条件是否已完整回流至正文与局限章节。\n"
	case chinesePaperWorkflow:
		extra = "\n## 中文论文结构要点\n\n- 请核对中文摘要、关键词、各级标题编号及参考文献格式是否符合目标期刊要求。\n"
	case humanitiesPaperWorkflow:
		extra = "\n## 人文社科论文核对要点\n\n- 请核对核心论点脉络、史料或文本引注规范与脚注/尾注体例一致性。\n"
	case thesisWorkflow:
		extra = "\n## 学位论文交付要点\n\n- 请核对中英文摘要、目录层级、致谢与学校学位论文格式规范。\n"
	case existingMaterialsWorkflow:
		extra = "\n## 已有材料成稿核对要点\n\n- 请核对原始材料出处标注及清点出的缺口项是否均已补齐或明确标记。\n"
	}
	return report + extra
}
