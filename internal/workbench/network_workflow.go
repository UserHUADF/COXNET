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
	"research-agent/internal/netsci"
)

type networkOptions = netsci.Options

type networkInputError string

func (e networkInputError) Error() string { return string(e) }

type networkTable struct {
	NetworkVersionID string         `json:"networkVersionId,omitempty"`
	NetworkPath      string         `json:"networkPath,omitempty"`
	NetworkSHA256    string         `json:"networkSHA256,omitempty"`
	NetworkDirected  bool           `json:"networkDirected,omitempty"`
	NetworkOptions   networkOptions `json:"networkOptions,omitzero"`
}

// Check the chosen version before starting a run, outside the queue's write transaction.
func (s *Store) validateNetworkFile(ctx context.Context, projectID, versionID string, directed bool, opt networkOptions, compute bool) (WorkspaceFile, netsci.Result, error) {
	file, err := s.workspaceVersion(ctx, projectID, versionID)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceFile{}, netsci.Result{}, networkInputError("请选择本项目工作区内已保存的边表版本。")
	}
	if err != nil {
		return WorkspaceFile{}, netsci.Result{}, err
	}
	switch strings.ToLower(path.Ext(file.Path)) {
	case ".csv", ".tsv", ".txt", ".edgelist":
	default:
		return WorkspaceFile{}, netsci.Result{}, networkInputError("请选择 CSV、TSV、TXT 或 .edgelist 边表。")
	}
	result, err := s.analyzeNetworkObject(ctx, file.SHA256, directed, opt, compute)
	return file, result, err
}

func (s *Store) analyzeNetworkObject(ctx context.Context, digest string, directed bool, opt networkOptions, compute bool) (netsci.Result, error) {
	raw, err := s.readObject(digest)
	if err != nil || digestHex(raw) != digest {
		return netsci.Result{}, networkInputError("边表缺失或内容与版本指纹不符，请重新导入。")
	}
	result, err := netsci.Analyze(ctx, raw, directed, opt, compute)
	if err != nil && ctx.Err() == nil {
		return netsci.Result{}, networkInputError(err.Error())
	}
	return result, err
}

func (s *Store) generateNetworkPaperStep(ctx context.Context, w *workflowExecution) (taskResult, error) {
	hasData := w.cfg.NetworkVersionID != ""
	switch w.stage.key {
	case "dataset", "baseline":
		compute := w.stage.key == "baseline"
		if !hasData {
			if compute {
				return taskResult{markdown: "# 网络鲁棒性基线\n\n本轮未绑定边表，未执行节点移除实验、删边实验或零模型检验。不得将计划中的对照写成实测结果。"}, nil
			}
			return taskResult{markdown: "# 网络数据卡\n\n未绑定边表，构网统计待补。理论研究应明确假设与证明条件。实证研究可另开一轮绑定边表，或按本轮固定的实验回执限定结论。\n\n" + reviewSourcesMarkdown(w.sources)}, nil
		}
		analysis, err := s.analyzeNetworkObject(ctx, w.cfg.NetworkSHA256, w.cfg.NetworkDirected, w.cfg.NetworkOptions, compute)
		if err != nil {
			if ctx.Err() != nil {
				return taskResult{}, ctx.Err()
			}
			return taskResult{}, workflowOutputError{err}
		}
		if compute {
			results, report := w.cfg.networkTable.experiment(analysis)
			// Persist the numerical series in the task's structured payload in the
			// same transaction as the report. A rerun gets a different task ID.
			data, err := json.Marshal(results)
			return taskResult{markdown: report, topicData: string(data)}, err
		}
		return taskResult{markdown: "# 网络数据卡\n\n" + w.cfg.networkTable.provenance(analysis.Profile) + analysis.Card + "\n\n" + reviewSourcesMarkdown(w.sources)}, nil
	case "check":
		_, manuscript, err := s.workflowArtifact(ctx, w.project.ProjectID, w.task.workflowRunID, "manuscript")
		if err != nil {
			return taskResult{}, err
		}
		report := networkPaperCheck(manuscript, w.sources, hasData, len(w.cfg.EvidenceTasks) > 0)
		return taskResult{markdown: report}, nil
	}

	scope := execScopeFromContext(ctx)
	if scope != nil {
		scope.networkEvidence = w.evidence
		if w.stage.key == "manuscript" && s.IsExecutorRoleConfigured(ctx, w.project.ProjectID, executor.RoleRevision) {
			scope.role = executor.RoleRevision
		}
	}
	var writing paperOptions
	if err := json.Unmarshal([]byte(w.options), &writing); err != nil {
		return taskResult{}, err
	}
	settings, err := json.Marshal(writing)
	if err != nil {
		return taskResult{}, err
	}
	var prompt strings.Builder
	prompt.WriteString(w.input)
	fmt.Fprintf(&prompt, "\n\n写作语言与用户要求（JSON）\n%s\n\n本轮固定文献元数据（JSON）\n%s", settings, w.evidence)
	// Reuse the complete draft for review and revision instead of sending all sections twice.
	for i, prev := range w.stages[:w.task.workflowStep] {
		if w.stage.key == "review" || w.stage.key == "manuscript" {
			switch prev.key {
			case "introduction", "methods", "results", "discussion":
				continue
			}
		}
		artifact, err := lookupWorkflowArtifact(ctx, s.db, w.project.ProjectID, w.task.workflowRunID, i, "")
		if err != nil {
			return taskResult{}, err
		}
		if scope != nil && w.stage.key == "review" && prev.key == "draft" {
			// Use the independent reviewer only when the draft's actual author is known.
			author := lookupExecutorRunModelQuery(ctx, s.db, w.project.ProjectID, artifact.ArtifactID)
			reviewer, _ := s.ExecutorRoleModelInfo(ctx, w.project.ProjectID, executor.RoleBlindReview)
			if author != "" && reviewer != "" {
				if _, err := executor.EvaluateAdversarialPolicy(executor.RoleBlindReview, reviewer, author, false); err == nil {
					scope.role, scope.forbidModelID = executor.RoleBlindReview, author
				}
			}
		}
		fmt.Fprintf(&prompt, "\n\n--- %s ---\n%s", prev.title, artifact.markdown)
	}
	markdown, err := streamTaskMarkdown(ctx, w.model, w.stage.prompt, prompt.String())
	if errors.Is(err, executor.ErrGateValidationFailed) {
		return taskResult{}, workflowOutputError{err}
	}
	if err != nil {
		return taskResult{}, err
	}
	if invalid := checkNetworkCitations(markdown, w.sources); invalid != nil {
		return taskResult{}, workflowOutputError{invalid}
	}
	return taskResult{markdown: markdown}, nil
}
