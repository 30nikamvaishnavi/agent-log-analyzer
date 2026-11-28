package rules

import (
	"fmt"
	"strings"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// ToolErrorRule detects general tool execution errors from status or error fields.
// When combined in the integrated Classifier, more specific step-level root causes
// (tool_timeout, invalid_arguments) take precedence on the same step to prevent
// double-counting a single failure.
type ToolErrorRule struct{}

func (r *ToolErrorRule) Name() string {
	return "tool_error"
}

func (r *ToolErrorRule) Type() classifier.FailureType {
	return classifier.FailureToolError
}

func (r *ToolErrorRule) Description() string {
	return "Detects tool execution errors reported via error status or non-empty error messages."
}

func (r *ToolErrorRule) Classify(run model.Run, _ classifier.RuleContext) []classifier.Failure {
	var failures []classifier.Failure
	for _, step := range run.Steps {
		if step.IsFinalAnswer() {
			continue
		}
		status := step.NormalizedStatus()
		errMsg := strings.TrimSpace(step.Error)
		if status == model.StatusError || status == "failed" || errMsg != "" {
			if status == model.StatusTimeout {
				continue
			}
			reason := fmt.Sprintf("tool %q failed with status %q", step.Tool, step.Status)
			if errMsg != "" {
				reason = fmt.Sprintf("tool %q returned error: %s", step.Tool, errMsg)
			}
			failures = append(failures, classifier.Failure{
				RunID:       run.RunID,
				Step:        step.Step,
				Tool:        step.Tool,
				Type:        r.Type(),
				Rule:        r.Name(),
				Severity:    "high",
				Explanation: reason,
			})
		}
	}
	return failures
}
