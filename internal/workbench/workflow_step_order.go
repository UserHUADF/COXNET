package workbench

import (
	"errors"
	"slices"
)

var errWorkflowStepOrder = errors.New("workflow step order violates step definitions or hard dependencies")
var errWorkflowHistoricalOrder = errors.New("旧版保存的步骤顺序无法满足当前步骤的前置条件。请下载已有成果，取消本轮后按新顺序启动。")

func hasOrderedDependencies(stages []workflowStage, index int) bool {
	if index < 0 || index >= len(stages) {
		return false
	}
	for _, key := range stages[index].dependsOn {
		if !slices.ContainsFunc(stages[:index], func(step workflowStage) bool { return step.key == key }) {
			return false
		}
	}
	return true
}

func workflowPrerequisitesMet(run WorkflowRun, stages []workflowStage, index int) bool {
	prerequisites := stages[index].dependsOn
	for _, key := range prerequisites {
		if !slices.ContainsFunc(run.Steps[:index], func(step WorkflowStep) bool {
			return step.Key == key && step.Status == taskSucceeded
		}) {
			return false
		}
	}
	// Preserve ordered execution. An intentionally omitted optional step may pass
	// once the target's hard prerequisites have been checked above.
	for i, preceding := range run.Steps[:index] {
		if preceding.Status != taskSucceeded && !(preceding.Status == workflowStepSkipped && stages[i].optional) {
			return false
		}
	}
	return true
}

func validateWorkflowStepOrder(workflowKey string, stepOrder []string) ([]string, error) {
	_, ok := orderedStages(workflowStages[workflowKey], stepOrder, true)
	if !ok {
		return nil, errWorkflowStepOrder
	}
	return slices.Clone(stepOrder), nil
}

// A new run must satisfy every hard dependency. Stored step numbers refer to
// the original order, even if a later release has tightened the dependency rules.
func orderedStages(defaults []workflowStage, keys []string, enforceDependencies bool) ([]workflowStage, bool) {
	if len(defaults) == 0 || len(keys) != len(defaults) {
		return nil, false
	}
	byKey := make(map[string]workflowStage, len(defaults))
	for _, stage := range defaults {
		byKey[stage.key] = stage
	}
	ordered := make([]workflowStage, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		stage, exists := byKey[key]
		if !exists || seen[key] {
			return nil, false
		}
		if enforceDependencies {
			for _, prereq := range stage.dependsOn {
				if !seen[prereq] {
					return nil, false
				}
			}
		}
		seen[key] = true
		ordered = append(ordered, stage)
	}
	return ordered, true
}

func workflowStagesForRun(workflowKey, optionsJSON string) []workflowStage {
	cfg, err := parseWorkflowRunConfig(optionsJSON)
	if err != nil {
		return nil
	}
	return cfg.stages(workflowKey)
}

// Software registration uses model-generated sample code only in the absence
// of actual sources. Plain source names were recorded even by earlier builds.
// Archives qualify only after the sources step has inspected their members.
func (cfg workflowRunConfig) stages(key string) []workflowStage {
	stages := stagesInOrder(key, cfg.StepOrder)
	if key != softwareRegistrationWorkflow || !(cfg.ProgramFromSources ||
		slices.ContainsFunc(cfg.Materials, func(m TurnReference) bool { return softwareSourcePath(m.Name) })) {
		return stages
	}
	stages = slices.Clone(stages)
	for i := range stages {
		if stages[i].key == "program" {
			stages[i].prompt = ""
		}
	}
	return stages
}

func stagesInOrder(workflowKey string, order []string) []workflowStage {
	defaults := workflowStages[workflowKey]
	if len(order) == 0 {
		return defaults
	}
	// Never attach a stored artifact to the wrong key on a damaged order.
	ordered, _ := orderedStages(defaults, order, false)
	return ordered
}

// The requested range, including any steps after a checkpoint, must be local.
// The first step is always executed, even when rerunning a previously skipped one.
func localWorkflowRange(stages []workflowStage, first, end int, skipped []string) bool {
	if end == workflowThroughLast {
		end = len(stages) - 1
	}
	if first < 0 || first > end || end >= len(stages) {
		return false
	}
	for i := first; i <= end; i++ {
		stage := stages[i]
		if stage.prompt != "" && (i == first || !stage.optional || !slices.Contains(skipped, stage.key)) {
			return false
		}
	}
	return true
}
