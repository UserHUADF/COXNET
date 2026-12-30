package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	projectEventWorkflowHITL = "workflow.hitl"

	HITLModeCoPilot    = "co-pilot"     // 默认推荐：常规步连跑，三道硬检查点必停待拍板
	HITLModeGateAuto   = "gate-auto"    // 夜间托管：中间检查点自动过门禁推进，四条件 SmartPause 智能熔断
	HITLModeStepByStep = "step-by-step" // 精雕模式：每一步落库后均暂停待研究者审阅
)

const (
	SmartPauseRepairExhausted = "gate_repair_exhausted"
	SmartPauseClaimRefuted    = "core_claim_refuted"
	SmartPauseReviewStalled   = "review_score_stalled"
	SmartPauseBudgetThreshold = "token_budget_threshold"
)

func ValidHITLMode(mode string) bool {
	switch strings.TrimSpace(mode) {
	case HITLModeCoPilot, HITLModeGateAuto, HITLModeStepByStep:
		return true
	default:
		return false
	}
}

type ProjectHITLState struct {
	ProjectID         string `json:"projectId"`
	Mode              string `json:"mode"` // "co-pilot" | "gate-auto" | "step-by-step"
	SmartPaused       bool   `json:"smartPaused"`
	SmartPauseReason  string `json:"smartPauseReason,omitempty"`
	SmartPauseMessage string `json:"smartPauseMessage,omitempty"`
	UpdatedAt         string `json:"updatedAt,omitempty"`
}

func (s *Store) projectHITLFilePath(projectID string) string {
	dataRoot := filepath.Dir(s.objectsDir)
	return filepath.Join(dataRoot, "project-hitl", projectID+".json")
}

func (s *Store) GetProjectHITLState(ctx context.Context, projectID string) (ProjectHITLState, error) {
	return s.projectHITLState(ctx, s.db, strings.TrimSpace(projectID))
}

// A mode confirmation and an automatic pause are ordered by the same project
// event sequence. The checkpoint containing the pause is committed with the
// run itself. Older checkpoints had no hitlMode and may already have been
// acknowledged in the legacy JSON file, so they must not re-arm a pause.
func (s *Store) projectHITLState(ctx context.Context, q workspaceQuery, projectID string) (ProjectHITLState, error) {
	var state ProjectHITLState
	var kind, summary, payload string
	err := q.QueryRowContext(ctx, `SELECT p.project_id, COALESCE(e.kind, ''), COALESCE(e.summary, ''),
		COALESCE(e.payload_json, ''), COALESCE(e.created_at, '')
		FROM projects p LEFT JOIN project_events e ON e.seq = (
			SELECT seq FROM project_events
			WHERE project_id = p.project_id AND (kind = ? OR (kind = ? AND
				CASE WHEN json_valid(payload_json) THEN json_extract(payload_json, '$.hitlMode') END IS NOT NULL))
			ORDER BY seq DESC LIMIT 1)
		WHERE p.project_id = ?`, projectEventWorkflowHITL, projectEventWorkflowCheckpoint, projectID).
		Scan(&state.ProjectID, &kind, &summary, &payload, &state.UpdatedAt)
	if err != nil {
		return ProjectHITLState{}, err
	}
	if kind == "" {
		return s.legacyProjectHITLState(projectID), nil
	}
	var event struct {
		Mode   string `json:"hitlMode"`
		Reason string `json:"smartPauseReason"`
	}
	if json.Unmarshal([]byte(payload), &event) != nil || !ValidHITLMode(event.Mode) {
		return ProjectHITLState{}, errors.New("invalid workflow mode event")
	}
	state.Mode = event.Mode
	if kind == projectEventWorkflowCheckpoint {
		if event.Mode != HITLModeGateAuto || event.Reason == "" {
			return ProjectHITLState{}, errors.New("invalid workflow pause event")
		}
		state.SmartPaused = true
		state.SmartPauseReason = event.Reason
		state.SmartPauseMessage = summary
	}
	return state, nil
}

func (s *Store) legacyProjectHITLState(projectID string) ProjectHITLState {
	def := ProjectHITLState{
		ProjectID: projectID,
		Mode:      HITLModeCoPilot,
	}
	raw, err := os.ReadFile(s.projectHITLFilePath(projectID))
	if err != nil {
		return def
	}
	var st ProjectHITLState
	if json.Unmarshal(raw, &st) != nil || !ValidHITLMode(st.Mode) {
		return def
	}
	st.ProjectID = projectID
	return st
}

var errHITLMode = errors.New("不支持的协同档位（可选 co-pilot、gate-auto 或 step-by-step）")

func (s *Store) SaveProjectHITLMode(ctx context.Context, projectID, mode string) (ProjectHITLState, error) {
	projectID = strings.TrimSpace(projectID)
	mode = strings.TrimSpace(mode)
	if !ValidHITLMode(mode) {
		return ProjectHITLState{}, errHITLMode
	}
	// Switching or re-confirming HITL mode clears any prior SmartPause latch.
	st := ProjectHITLState{ProjectID: projectID, Mode: mode}
	err := s.db.QueryRowContext(ctx, `INSERT INTO project_events
		(project_id, kind, entity_id, summary, payload_json, created_at)
		SELECT project_id, ?, project_id, ?, json_object('hitlMode', ?), ? FROM projects
		WHERE project_id = ? RETURNING created_at`, projectEventWorkflowHITL, "已确认工作流协同档位 "+mode,
		mode, time.Now().UTC().Format(createdAtLayout), projectID).Scan(&st.UpdatedAt)
	if err != nil {
		return ProjectHITLState{}, err
	}
	return st, nil
}

// EvaluateSmartPause checks the 4 circuit-breaker conditions in `gate-auto` overnight mode (§5.6 #3):
//  1. Single-step deterministic gate warm repair failed 2 consecutive times (`gate_repair_exhausted`);
//  2. A core claim in `research/claim-ledger.md` transitioned to `refuted` (`core_claim_refuted`);
//  3. Multi-round automatic review score stalled or regressed across 2 consecutive rounds (`review_score_stalled`);
//  4. Project model dispatch count reached >= 90% of `max_model_runs` budget (`token_budget_threshold`).
func (s *Store) EvaluateSmartPause(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, projectID string, repairExhausted bool) (tripped bool, reason, message string) {
	if repairExhausted {
		return true, SmartPauseRepairExhausted, "SmartPause 智能熔断：单步确定性门禁连续 2 次热修补仍未通过，已安全挂起等待人工介入。"
	}

	// Condition 2: Check whether claim-ledger.md records any refuted core claim.
	if wf, err := currentWorkspaceFile(ctx, q, projectID, ProjectClaimLedgerPath); err == nil {
		if raw, rErr := s.readObject(wf.SHA256); rErr == nil {
			if parseClaimLedgerMarkdown(string(raw)).Refuted > 0 {
				return true, SmartPauseClaimRefuted, "SmartPause 智能熔断：核心主张账本检出「已推翻 / refuted」负结果，已挂起等待研究者拍板研究树转向分支。"
			}
		}
	}

	// Condition 3: Check latest automatic review for 2 consecutive rounds of stalled/regressed score.
	var roundsJSON string
	if err := q.QueryRowContext(ctx, `SELECT rounds_json FROM automatic_reviews
		WHERE project_id = ? ORDER BY rowid DESC LIMIT 1`, projectID).Scan(&roundsJSON); err == nil && roundsJSON != "" {
		var rounds []automaticReviewRound
		if json.Unmarshal([]byte(roundsJSON), &rounds) == nil && len(rounds) >= 2 {
			prev, curr := rounds[len(rounds)-2], rounds[len(rounds)-1]
			if curr.Score <= prev.Score {
				return true, SmartPauseReviewStalled, fmt.Sprintf("SmartPause 智能熔断：自动审稿总分连续两轮停滞或回落（%g → %g），已安全挂起。", prev.Score, curr.Score)
			}
		}
	}

	// Condition 4: Check project model run budget >= 90% watermark.
	var maxRuns, usedRuns int
	if err := q.QueryRowContext(ctx, `SELECT max_model_runs, model_runs_used FROM projects WHERE project_id = ?`,
		projectID).Scan(&maxRuns, &usedRuns); err == nil && maxRuns > 0 {
		threshold := max(1, (maxRuns*9+9)/10) // ceil(0.9 * maxRuns)
		if usedRuns >= threshold {
			return true, SmartPauseBudgetThreshold, fmt.Sprintf("SmartPause 智能熔断：项目模型调用水位（%d/%d）已触及 90%% 预算警戒线，已安全挂起。", usedRuns, maxRuns)
		}
	}

	return false, "", ""
}

func (s *Store) handleGetProjectHITL(w http.ResponseWriter, r *http.Request) {
	st, err := s.GetProjectHITLState(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "项目不存在。")
		return
	}
	if err != nil {
		writeStoreError(w, "read project HITL mode", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Store) handlePutProjectHITL(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Mode string `json:"mode"`
	}
	if !readJSON(w, r, &input, 2048) {
		return
	}
	st, err := s.SaveProjectHITLMode(r.Context(), r.PathValue("id"), input.Mode)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "项目不存在。")
	case errors.Is(err, errHITLMode):
		writeError(w, http.StatusBadRequest, "INVALID_INPUT", err.Error())
	case err != nil:
		writeStoreError(w, "save project HITL mode", err)
	default:
		writeJSON(w, http.StatusOK, st)
	}
}
