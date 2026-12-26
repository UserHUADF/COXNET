package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"research-agent/internal/executor"
	"research-agent/internal/inference"
)

type networkTable struct {
	NetworkVersionID string         `json:"networkVersionId,omitempty"`
	NetworkPath      string         `json:"networkPath,omitempty"`
	NetworkSHA256    string         `json:"networkSHA256,omitempty"`
	NetworkDirected  bool           `json:"networkDirected,omitempty"`
	NetworkOptions   networkOptions `json:"networkOptions,omitzero"`
}

// Check the chosen version before starting a run, outside the queue's write transaction.
func (s *Store) validateNetworkFile(ctx context.Context, projectID, versionID string, directed bool, opt networkOptions, compute bool) (WorkspaceFile, networkProfile, error) {
	file, err := s.workspaceVersion(ctx, projectID, versionID)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceFile{}, networkProfile{}, networkInputError("请选择本项目工作区内已保存的边表版本。")
	}
	if err != nil {
		return WorkspaceFile{}, networkProfile{}, err
	}
	switch strings.ToLower(path.Ext(file.Path)) {
	case ".csv", ".tsv", ".txt", ".edgelist":
	default:
		return WorkspaceFile{}, networkProfile{}, networkInputError("请选择 CSV、TSV、TXT 或 .edgelist 边表。")
	}
	profile, err := s.readNetworkProfile(ctx, file.SHA256, directed, opt, compute)
	return file, profile, err
}

func (s *Store) readNetworkProfile(ctx context.Context, digest string, directed bool, opt networkOptions, baseline bool) (networkProfile, error) {
	raw, err := s.readObject(digest)
	if err != nil || digestHex(raw) != digest {
		return networkProfile{}, networkInputError("边表缺失或内容与版本指纹不符，请重新导入。")
	}
	profile, err := profileNetworkWithOptions(ctx, raw, directed, opt, baseline)
	if err != nil && ctx.Err() == nil {
		return networkProfile{}, networkInputError(err.Error())
	}
	if err == nil && opt.EdgeBudget > profile.Edges {
		return networkProfile{}, networkInputError(fmt.Sprintf("删边预算超过清洗后的 %d 条有效边，请调低预算。", profile.Edges))
	}
	return profile, err
}

func (s *Store) generateNetworkPaperStep(ctx context.Context, model *inference.Client, projectID string, task Task, stages []workflowStage, input, evidence, options string) (taskResult, error) {
	stage := stages[task.workflowStep]
	cfg := parseWorkflowRunConfig(options)
	var sources []reviewSource
	if err := json.Unmarshal([]byte(evidence), &sources); err != nil {
		return taskResult{}, err
	}
	hasData := cfg.NetworkVersionID != ""
	switch stage.key {
	case "dataset", "baseline":
		compute := stage.key == "baseline"
		if !hasData {
			if compute {
				return taskResult{markdown: "# 网络鲁棒性基线\n\n本轮未绑定边表，未执行节点移除实验、删边实验或零模型检验。不得将计划中的对照写成实测结果。"}, nil
			}
			return taskResult{markdown: "# 网络数据卡\n\n未绑定边表，构网统计待补。理论研究应明确假设与证明条件。实证研究可另开一轮绑定边表，或按本轮固定的实验回执限定结论。\n\n" + reviewSourcesMarkdown(sources)}, nil
		}
		profile, err := s.readNetworkProfile(ctx, cfg.NetworkSHA256, cfg.NetworkDirected, cfg.NetworkOptions, compute)
		if err != nil {
			return taskResult{}, workflowOutputError{err}
		}
		provenance := cfg.networkTable.provenance(profile)
		if compute {
			results, report, err := computeNetworkExperiment(ctx, cfg.networkTable, profile)
			if err != nil {
				return taskResult{}, err
			}
			// Persist the numerical series in the task's structured payload in the
			// same transaction as the report. A rerun gets a different task ID.
			data, err := json.Marshal(results)
			return taskResult{markdown: report, topicData: string(data)}, err
		}
		return taskResult{markdown: "# 网络数据卡\n\n" + provenance + profile.card + "\n\n" + reviewSourcesMarkdown(sources)}, nil
	case "check":
		_, manuscript, err := s.workflowArtifact(ctx, projectID, task.workflowRunID, "manuscript")
		if err != nil {
			return taskResult{}, err
		}
		report := networkPaperCheck(manuscript, sources, hasData, len(cfg.EvidenceTasks) > 0)
		return taskResult{markdown: report}, nil
	}

	scope := execScopeFromContext(ctx)
	if scope != nil {
		scope.networkEvidence = evidence
		if stage.key == "manuscript" && s.IsExecutorRoleConfigured(ctx, projectID, executor.RoleRevision) {
			scope.role = executor.RoleRevision
		}
	}
	var writing paperOptions
	if err := json.Unmarshal([]byte(options), &writing); err != nil {
		return taskResult{}, err
	}
	settings, err := json.Marshal(writing)
	if err != nil {
		return taskResult{}, err
	}
	var prompt strings.Builder
	prompt.WriteString(input)
	fmt.Fprintf(&prompt, "\n\n写作语言与用户要求（JSON）\n%s\n\n本轮固定文献元数据（JSON）\n%s", settings, evidence)
	// Reuse the complete draft for review and revision instead of sending all sections twice.
	for i, prev := range stages[:task.workflowStep] {
		if stage.key == "review" || stage.key == "manuscript" {
			switch prev.key {
			case "introduction", "methods", "results", "discussion":
				continue
			}
		}
		artifact, err := lookupWorkflowArtifact(ctx, s.db, projectID, task.workflowRunID, i, "")
		if err != nil {
			return taskResult{}, err
		}
		if scope != nil && stage.key == "review" && prev.key == "draft" {
			// Use the independent reviewer only when the draft's actual author is known.
			author := lookupExecutorRunModelQuery(ctx, s.db, projectID, artifact.ArtifactID)
			reviewer, _ := s.ExecutorRoleModelInfo(ctx, projectID, executor.RoleBlindReview)
			if author != "" && reviewer != "" {
				if _, err := executor.EvaluateAdversarialPolicy(executor.RoleBlindReview, reviewer, author, false); err == nil {
					scope.role, scope.forbidModelID = executor.RoleBlindReview, author
				}
			}
		}
		fmt.Fprintf(&prompt, "\n\n--- %s ---\n%s", prev.title, artifact.markdown)
	}
	markdown, err := streamTaskMarkdown(ctx, model, stage.prompt, prompt.String())
	if errors.Is(err, executor.ErrGateValidationFailed) {
		return taskResult{}, workflowOutputError{err}
	}
	if err != nil {
		return taskResult{}, err
	}
	if invalid := checkNetworkCitations(markdown, sources); invalid != nil {
		return taskResult{}, workflowOutputError{invalid}
	}
	return taskResult{markdown: markdown}, nil
}
