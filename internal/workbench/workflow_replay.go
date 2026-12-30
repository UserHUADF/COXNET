package workbench

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

// Validate the potentially large file outside the write transaction. A replay
// needs only the immutable version in its receipt. The authoritative receipt
// check still happens inside the transaction, including concurrent retries.
func (s *Store) prepareNetworkLaunch(ctx context.Context, projectID string, req *workflowRequest) error {
	var recorded bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM workflow_requests WHERE project_id = ? AND request_id = ?
	)`, projectID, req.RequestID).Scan(&recorded); err != nil || recorded {
		return err
	}
	file, _, err := s.validateNetworkFile(ctx, projectID, req.NetworkVersionID, req.NetworkDirected, req.NetworkOptions, false)
	if err != nil {
		return err
	}
	req.networkFile = &file
	return nil
}

func replayWorkflowRequest(ctx context.Context, tx *sql.Tx, projectID, action string, req workflowRequest) (WorkflowRun, bool, error) {
	var runID, recordedAction, recordedEnd, recordedStep, recordedReason string
	var recordedModelID sql.NullString
	var revision, recordedCandidate int
	err := tx.QueryRowContext(ctx, `SELECT run_id, action, expected_revision, through_step, step_key, skip_reason, topic_number, requested_model_id
		FROM workflow_requests WHERE project_id = ? AND request_id = ?`, projectID, req.RequestID).
		Scan(&runID, &recordedAction, &revision, &recordedEnd, &recordedStep, &recordedReason, &recordedCandidate, &recordedModelID)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkflowRun{}, false, nil
	}
	if err != nil {
		return WorkflowRun{}, false, err
	}
	if recordedAction != action || revision != req.ExpectedRevision || recordedEnd != req.ThroughStep ||
		recordedStep != req.StepKey || recordedReason != req.Reason || recordedCandidate != req.CandidateNumber ||
		(action != workflowStart && runID != req.RunID) {
		return WorkflowRun{}, false, errRequestConflict
	}
	run, err := readWorkflow(ctx, tx, projectID, runID)
	if err != nil {
		return WorkflowRun{}, false, err
	}
	if action == workflowStart {
		err = matchWorkflowLaunch(ctx, tx, projectID, run, req, recordedModelID)
	} else {
		// Reject launch-only options on a replay just as on a fresh action.
		_, _, err = workflowStartSettings(ctx, tx, projectID, run.WorkflowKey, action, req)
	}
	if err != nil {
		return WorkflowRun{}, false, err
	}
	return run, true, nil
}

func launchCheckpoints(key string, req workflowRequest) bool {
	if req.Checkpoints != nil {
		return *req.Checkpoints
	}
	return defaultTemplateCheckpoints(key)
}

// Compare user-selected IDs against the frozen receipt before normalizing the
// remaining options. Materials, model profiles and evidence may no longer be
// present. Replaying a request must neither resolve them again nor replace them.
func matchWorkflowLaunch(ctx context.Context, tx *sql.Tx, projectID string, run WorkflowRun, req workflowRequest, recordedModelID sql.NullString) error {
	requested, recorded := req.ModelID, recordedModelID.String
	if !recordedModelID.Valid {
		// Older receipts treated an omitted model as the global default.
		recorded = run.modelID
		if requested == "" {
			requested = defaultModelID
		}
	}
	if requested != recorded || !run.stepModels.matches(req.StepModelIDs) ||
		launchCheckpoints(run.WorkflowKey, req) != run.templateCheckpoints || req.NetworkVersionID != run.NetworkVersionID {
		return errRequestConflict
	}
	if run.NetworkVersionID != "" {
		req.networkFile = &WorkspaceFile{VersionID: run.NetworkVersionID, Path: run.NetworkPath, SHA256: run.NetworkSHA256}
	}
	var refs struct {
		MaterialIDs     []string `json:"materialIds"`
		EvidenceTaskIDs []string `json:"evidenceTaskIds"`
	}
	if err := json.Unmarshal([]byte(run.optionsJSON), &refs); err != nil {
		return err
	}
	var materialIDs []string
	switch {
	case req.Course != nil:
		course := *req.Course
		materialIDs, course.MaterialIDs = course.MaterialIDs, nil
		req.Course = &course
	case req.Software != nil:
		software := *req.Software
		materialIDs, software.MaterialIDs = software.MaterialIDs, nil
		req.Software = &software
	case req.Patent != nil:
		patent := *req.Patent
		materialIDs, patent.MaterialIDs = patent.MaterialIDs, nil
		req.Patent = &patent
	}
	if !slices.Equal(materialIDs, refs.MaterialIDs) || !slices.Equal(req.EvidenceTaskIDs, refs.EvidenceTaskIDs) ||
		!slices.Equal(req.StepOrder, run.StepOrder) {
		return errRequestConflict
	}
	// The persisted order predates any later dependency changes.
	req.EvidenceTaskIDs, req.StepOrder = nil, nil
	options, target, err := workflowStartSettings(ctx, tx, projectID, run.WorkflowKey, workflowStart, req)
	if err != nil {
		return err
	}
	if target != run.TargetPaperCount {
		return errRequestConflict
	}
	if options == run.optionsJSON {
		return nil
	}
	// The launch settings can be encoded either from a struct or from a
	// merged option map. Ignore key order and only the already-checked inputs.
	var frozen, normalized map[string]json.RawMessage
	if err := json.Unmarshal([]byte(run.optionsJSON), &frozen); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(options), &normalized); err != nil {
		return err
	}
	for _, key := range []string{"materialIds", "materials", "evidenceTaskIds", "evidenceTasks", "stepOrder", "programFromSources"} {
		delete(frozen, key)
	}
	if !maps.EqualFunc(frozen, normalized, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
		return errRequestConflict
	}
	return nil
}
