package rules

import (
	"encoding/json"
	"fmt"
	"strings"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// InvalidArgumentsRule detects structured validation errors and invalid tool argument failures.
type InvalidArgumentsRule struct{}

func (r *InvalidArgumentsRule) Name() string {
	return "invalid_arguments"
}

func (r *InvalidArgumentsRule) Type() classifier.FailureType {
	return classifier.FailureInvalidArguments
}

func (r *InvalidArgumentsRule) Description() string {
	return "Detects invalid tool arguments using structured validation payloads and argument error messages."
}

func (r *InvalidArgumentsRule) Classify(run model.Run, _ classifier.RuleContext) []classifier.Failure {
	var failures []classifier.Failure
	for _, step := range run.Steps {
		if matched, reason := IsInvalidArgumentsStep(step); matched {
			failures = append(failures, classifier.Failure{
				RunID:       run.RunID,
				Step:        step.Step,
				Tool:        step.Tool,
				Type:        r.Type(),
				Rule:        r.Name(),
				Severity:    "medium",
				Explanation: reason,
			})
		}
	}
	return failures
}

// IsInvalidArgumentsStep checks whether a step failed due to invalid or malformed arguments.
func IsInvalidArgumentsStep(step model.LogEntry) (bool, string) {
	if step.IsFinalAnswer() {
		return false, ""
	}

	// Check structured JSON validation markers in output.
	if len(step.Output) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(step.Output, &obj); err == nil {
			if code, ok := obj["code"].(string); ok {
				upper := strings.ToUpper(code)
				if upper == "INVALID_ARGUMENT" || upper == "INVALID_ARGUMENTS" || upper == "VALIDATION_ERROR" {
					return true, fmt.Sprintf("tool %q returned structured validation code %q", step.Tool, code)
				}
			}
			for _, key := range []string{"validation_error", "validation_errors", "invalid_fields", "invalid_arguments"} {
				if _, exists := obj[key]; exists {
					return true, fmt.Sprintf("tool %q returned structured %s in output", step.Tool, key)
				}
			}
		}
	}

	combined := strings.ToLower(strings.TrimSpace(step.Error + " " + step.OutputText()))
	if combined == "" {
		return false, ""
	}

	patterns := []string{
		"invalid argument",
		"invalid arguments",
		"invalid_argument",
		"invalid parameter",
		"invalid params",
		"missing required",
		"required field",
		"required parameter",
		"validation error",
		"validation failed",
		"schema validation",
		"schema error",
		"type mismatch",
		"invalid type",
		"unexpected field",
		"unknown field",
		"malformed input",
		"must be a ",
		"cannot be negative",
		"out of range",
	}

	// Only check output text for patterns if step actually errored or explicitly states a validation failure,
	// avoiding false positives on normal successful tool outputs.
	searchTarget := strings.ToLower(step.Error)
	if step.NormalizedStatus() == model.StatusError || strings.Contains(combined, "validation_error") {
		searchTarget = combined
	}

	for _, pat := range patterns {
		if strings.Contains(searchTarget, pat) {
			msg := step.Error
			if msg == "" {
				msg = step.OutputText()
			}
			return true, fmt.Sprintf("tool %q rejected invalid arguments: %s", step.Tool, msg)
		}
	}

	return false, ""
}
