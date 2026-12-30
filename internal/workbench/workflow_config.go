package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	defaultMaxStepRetries    = 2
	minMaxStepRetries        = 1
	maxMaxStepRetries        = 5
	maxWorkflowEvidenceTasks = 8
)

var (
	errWorkflowRunConfig    = errors.New("invalid workflow run configuration")
	errWorkflowRetryBudget  = errors.New("workflow step retry budget exceeded")
	errWorkflowContest      = errors.New("invalid math modeling contest")
	errWorkflowEvidenceTask = errors.New("invalid workflow evidence task")
)

type workflowEvidenceTask struct {
	TaskID         string `json:"taskId"`
	Instruction    string `json:"instruction"`
	InputPath      string `json:"inputPath"`
	InputVersionID string `json:"inputVersionId"`
	InputSHA256    string `json:"inputSha256"`
	PairedRows     int    `json:"pairedRows"`
	SkippedRows    int    `json:"skippedRows"`
	BaselineMean   string `json:"baselineMean"`
	VariantMean    string `json:"variantMean"`
	MeanDifference string `json:"meanDifference"`
}

type workflowRunConfig struct {
	networkTable
	Language           string                 `json:"language,omitempty"`
	Materials          []TurnReference        `json:"materials,omitempty"`
	ProgramFromSources bool                   `json:"programFromSources,omitempty"`
	SkippedSteps       []string               `json:"skippedSteps,omitempty"`
	MaxStepRetries     int                    `json:"maxStepRetries,omitempty"`
	ContestID          string                 `json:"contestId,omitempty"`
	StepOrder          []string               `json:"stepOrder,omitempty"`
	EvidenceTaskIDs    []string               `json:"evidenceTaskIds,omitempty"`
	EvidenceTasks      []workflowEvidenceTask `json:"evidenceTasks,omitempty"`
}

func parseWorkflowRunConfig(optionsJSON string) (workflowRunConfig, error) {
	var cfg workflowRunConfig
	if optionsJSON != "" && optionsJSON != "{}" {
		if err := json.Unmarshal([]byte(optionsJSON), &cfg); err != nil {
			return workflowRunConfig{}, fmt.Errorf("decode stored workflow settings: %w", err)
		}
	}
	return cfg, nil
}

func freezeWorkflowEvidenceTasks(ctx context.Context, tx *sql.Tx, projectID string, taskIDs []string) ([]workflowEvidenceTask, error) {
	if len(taskIDs) == 0 {
		return nil, nil
	}
	if len(taskIDs) > maxWorkflowEvidenceTasks {
		return nil, errWorkflowEvidenceTask
	}
	seen := make(map[string]bool, len(taskIDs))
	frozen := make([]workflowEvidenceTask, 0, len(taskIDs))
	for _, id := range taskIDs {
		if !validRequestID(id) || seen[id] {
			return nil, errWorkflowEvidenceTask
		}
		seen[id] = true
		report, err := readExperimentReport(ctx, tx, projectID, id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, errExperimentEvidence) {
				return nil, errWorkflowEvidenceTask
			}
			return nil, err
		}
		var instruction string
		if err := tx.QueryRowContext(ctx, `SELECT instruction FROM tasks WHERE project_id = ? AND task_id = ?`, projectID, id).Scan(&instruction); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, errWorkflowEvidenceTask
			}
			return nil, err
		}
		frozen = append(frozen, workflowEvidenceTask{
			TaskID:         id,
			Instruction:    instruction,
			InputPath:      report.Input.Path,
			InputVersionID: report.Input.VersionID,
			InputSHA256:    report.Input.SHA256,
			PairedRows:     report.Metrics.PairedRows,
			SkippedRows:    report.Metrics.SkippedRows,
			BaselineMean:   report.Metrics.BaselineMean.String(),
			VariantMean:    report.Metrics.VariantMean.String(),
			MeanDifference: report.Metrics.MeanDifference.String(),
		})
	}
	return frozen, nil
}

func (cfg workflowRunConfig) evidenceContext() string {
	if len(cfg.EvidenceTasks) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("\n\n本轮衔接的配对实验计算回执（已固定输入版本与摘要，请严格依据下列数值引用，勿篡改）：\n")
	for _, ev := range cfg.EvidenceTasks {
		fmt.Fprintf(&out, "- 任务 %s（%s）：数据 %s（版本 %s，SHA-256 %s），有效 %d 行 / 跳过 %d 行，基线均值 %s，方案均值 %s，平均差 %s。\n",
			ev.TaskID, ev.Instruction, ev.InputPath, ev.InputVersionID, ev.InputSHA256,
			ev.PairedRows, ev.SkippedRows, ev.BaselineMean, ev.VariantMean, ev.MeanDifference)
	}
	return out.String()
}

func applyWorkflowRunConfig(ctx context.Context, tx *sql.Tx, projectID, baseOptionsJSON, key, action string, req workflowRequest) (string, error) {
	if action != workflowStart {
		if len(req.SkippedSteps) != 0 || req.MaxStepRetries != 0 || req.ContestID != "" || len(req.StepOrder) != 0 {
			return "", errWorkflowRunConfig
		}
		if len(req.EvidenceTaskIDs) != 0 {
			return "", errWorkflowEvidenceTask
		}
		return baseOptionsJSON, nil
	}
	if req.MaxStepRetries != 0 && (req.MaxStepRetries < minMaxStepRetries || req.MaxStepRetries > maxMaxStepRetries) {
		return "", errWorkflowRunConfig
	}
	stages := workflowStages[key]
	var stepOrder []string
	if len(req.StepOrder) > 0 {
		validated, err := validateWorkflowStepOrder(key, req.StepOrder)
		if err != nil {
			return "", err
		}
		stepOrder = validated
	}
	var skipped []string
	if len(req.SkippedSteps) > 0 {
		seen := make(map[string]bool, len(req.SkippedSteps))
		for _, stepKey := range req.SkippedSteps {
			if seen[stepKey] {
				return "", errWorkflowRunConfig
			}
			idx := slices.IndexFunc(stages, func(s workflowStage) bool { return s.key == stepKey })
			if idx < 0 || !stages[idx].optional {
				return "", errWorkflowRunConfig
			}
			seen[stepKey] = true
		}
		for _, stage := range stages {
			if seen[stage.key] {
				skipped = append(skipped, stage.key)
			}
		}
	}
	var contest *mathModelingContest
	if req.ContestID != "" {
		if key != mathModelingWorkflow {
			return "", errWorkflowContest
		}
		matched, ok := mathModelingContestFor(req.ContestID)
		if !ok {
			return "", errWorkflowContest
		}
		contest = &matched
	} else if key == mathModelingWorkflow {
		matched, _ := mathModelingContestFor(defaultMathModelingContestID)
		contest = &matched
	}
	evidenceTasks, err := freezeWorkflowEvidenceTasks(ctx, tx, projectID, req.EvidenceTaskIDs)
	if err != nil {
		return "", err
	}
	if len(skipped) == 0 && req.MaxStepRetries == 0 && contest == nil && len(stepOrder) == 0 && len(evidenceTasks) == 0 && req.networkFile == nil {
		return baseOptionsJSON, nil
	}
	merged := make(map[string]any)
	if baseOptionsJSON != "" && baseOptionsJSON != "{}" {
		if err := json.Unmarshal([]byte(baseOptionsJSON), &merged); err != nil {
			return "", err
		}
	}
	if len(skipped) > 0 {
		merged["skippedSteps"] = skipped
	}
	if req.MaxStepRetries > 0 {
		merged["maxStepRetries"] = req.MaxStepRetries
	}
	if len(stepOrder) > 0 {
		merged["stepOrder"] = stepOrder
	}
	if contest != nil {
		merged["contestId"] = contest.ID
		merged["language"] = contest.Language
	}
	if file := req.networkFile; file != nil {
		merged["networkVersionId"] = file.VersionID
		merged["networkPath"] = file.Path
		merged["networkSHA256"] = file.SHA256
		merged["networkDirected"] = req.NetworkDirected
		if req.NetworkOptions != (networkOptions{}) {
			merged["networkOptions"] = req.NetworkOptions
		}
	}
	if len(evidenceTasks) > 0 {
		merged["evidenceTaskIds"] = req.EvidenceTaskIDs
		merged["evidenceTasks"] = evidenceTasks
	}
	body, err := json.Marshal(merged)
	return string(body), err
}
