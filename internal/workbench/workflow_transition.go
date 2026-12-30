package workbench

import "slices"

// workflowTransition describes a validated change to an existing cursor or a
// new run. Only QUEUED transitions may create work. The store applies the
// cursor, queue changes, receipt and event together in one transaction.
type workflowTransition struct {
	status                     string
	step, rangeStart, rangeEnd int
	sourceTurnID               string
	selectedTopic              int
	stopTaskAs                 string
	skipRequestID              string
	supersede                  bool
}

func planWorkflowTransition(current WorkflowRun, stages []workflowStage, action string, req workflowRequest) (workflowTransition, error) {
	if action != workflowStart {
		if current.RunID == "" || current.RunID != req.RunID || current.Revision != req.ExpectedRevision {
			return workflowTransition{}, errTaskRevision
		}
		if current.Status == workflowImported {
			return workflowTransition{}, errWorkflowState
		}
	}
	if req.ThroughStep != "" && action != workflowStart && action != workflowContinue {
		return workflowTransition{}, errWorkflowRange
	}
	end, err := workflowEndIndex(stages, req.ThroughStep)
	if err != nil {
		return workflowTransition{}, err
	}

	next := workflowTransition{
		status: taskQueued, step: current.step, rangeStart: current.rangeStart, rangeEnd: current.rangeEnd,
		selectedTopic: current.selectedTopic, sourceTurnID: current.rangeSourceTurnID,
	}
	switch action {
	case workflowStart:
		if current.RunID != "" && current.Status != workflowDone && current.Status != taskCancelled && current.Status != workflowImported {
			return workflowTransition{}, errWorkflowState
		}
		first := nextWorkflowStep(stages, req.SkippedSteps, 0)
		if first == len(stages) {
			return workflowTransition{}, errWorkflowRunConfig
		}
		next = workflowTransition{status: taskQueued, rangeEnd: end, step: first, sourceTurnID: req.sourceTurnID}
		if end != workflowThroughLast && first > end {
			// Never silently expand a range containing only omitted steps.
			next.status = workflowRangeCompleted
		}
	case workflowPause, workflowCancel:
		if action == workflowPause {
			if current.Status != taskQueued && current.Status != taskRunning {
				return workflowTransition{}, errWorkflowState
			}
			next.status = workflowPaused
		} else {
			switch current.Status {
			case taskQueued, taskRunning, workflowPaused, workflowWaiting, workflowWaitingTopic, workflowRangeCompleted, taskFailed, taskInterrupted:
				next.status = taskCancelled
			default:
				return workflowTransition{}, errWorkflowState
			}
		}
		switch current.Status {
		case taskQueued:
			next.stopTaskAs = taskCancelled
		case taskRunning:
			next.stopTaskAs, next.status = taskCancelling, taskCancelling
			if action == workflowPause {
				next.status = workflowPausing
			}
		}
	case workflowRerun:
		step, err := rerunnableStep(current, stages, req.StepKey)
		if err != nil {
			return workflowTransition{}, err
		}
		if current.WorkflowKey == topicWorkflow && step <= topicShortlistStep {
			next.selectedTopic = 0
		}
		next.step, next.rangeStart, next.rangeEnd = step, step, step
		next.sourceTurnID, next.supersede = "", true
	case workflowSelectTopic:
		if current.Status != workflowWaitingTopic || current.TopicChoice == nil {
			return workflowTransition{}, errWorkflowState
		}
		if _, ok := current.TopicChoice.candidate(req.CandidateNumber); !ok {
			return workflowTransition{}, errTopicCandidate
		}
		next.selectedTopic = req.CandidateNumber
		if current.rangeEnd == topicShortlistStep {
			next.status = workflowRangeCompleted
		}
	case workflowSkip:
		if current.SkipStepKey == "" || current.SkipStepKey != req.StepKey {
			return workflowTransition{}, errWorkflowState
		}
		next.status, next.skipRequestID = workflowDone, req.RequestID
		next.rangeStart, next.rangeEnd = next.step, next.step
	case workflowContinue:
		switch current.Status {
		case workflowRangeCompleted:
			if end != workflowThroughLast && end < current.step {
				return workflowTransition{}, errWorkflowRange
			}
			next.rangeStart, next.rangeEnd, next.sourceTurnID = current.step, end, req.sourceTurnID
		case workflowWaiting, workflowPaused, taskFailed, taskInterrupted:
			if req.ThroughStep != "" {
				return workflowTransition{}, errWorkflowRange
			}
		default:
			return workflowTransition{}, errWorkflowState
		}
	default:
		return workflowTransition{}, errWorkflowState
	}
	if next.status == taskQueued && !hasOrderedDependencies(stages, next.step) {
		return workflowTransition{}, errWorkflowHistoricalOrder
	}
	return next, nil
}

func nextWorkflowStep(stages []workflowStage, skipped []string, start int) int {
	for start < len(stages) && slices.Contains(skipped, stages[start].key) {
		start++
	}
	return start
}

// Advance in the saved order. A topic decision is part of the completed
// shortlist, so it precedes the range boundary and ordinary checkpoints.
func advanceWorkflowStep(key string, stages []workflowStage, skipped []string, step, end int, checkpoints, confirmEach bool) (int, string) {
	next := nextWorkflowStep(stages, skipped, step+1)
	switch {
	case next >= len(stages):
		return len(stages) - 1, workflowDone
	case checkpoints && key == topicWorkflow && step == topicShortlistStep:
		return next, workflowWaitingTopic
	case end != workflowThroughLast && next > end:
		return next, workflowRangeCompleted
	case confirmEach || (checkpoints && stages[step].checkpoint):
		return next, workflowWaiting
	default:
		return next, taskQueued
	}
}

func workflowRerunEligibility(run WorkflowRun, stages []workflowStage, index int) error {
	switch run.Status {
	case workflowDone, workflowWaiting, workflowWaitingTopic, workflowRangeCompleted, workflowPaused, taskFailed, taskInterrupted:
	default:
		return errWorkflowState
	}
	switch run.Steps[index].Status {
	case taskSucceeded, workflowStepStale, workflowStepSkipped:
	default:
		return errWorkflowState
	}
	if !workflowPrerequisitesMet(run, stages, index) {
		return errWorkflowDependency
	}
	if run.WorkflowKey == topicWorkflow && index == topicContractStep && run.selectedTopic == 0 {
		return errWorkflowState
	}
	return nil
}

func rerunnableStep(run WorkflowRun, stages []workflowStage, key string) (int, error) {
	for i, step := range run.Steps {
		if step.Key == key {
			return i, workflowRerunEligibility(run, stages, i)
		}
	}
	return 0, errWorkflowStep
}

func workflowEndIndex(stages []workflowStage, throughStep string) (int, error) {
	if throughStep == "" {
		return workflowThroughLast, nil
	}
	for i, stage := range stages {
		if stage.key == throughStep {
			return i, nil
		}
	}
	return 0, errWorkflowRange
}
