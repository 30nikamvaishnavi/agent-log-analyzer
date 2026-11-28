package rules

import (
	"fmt"
	"strings"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// TimeoutRule detects tool execution timeouts via status, error messages, or latency threshold.
type TimeoutRule struct{}

func (r *TimeoutRule) Name() string {
	return "tool_timeout"
}

func (r *TimeoutRule) Type() classifier.FailureType {
	return classifier.FailureToolTimeout
}

func (r *TimeoutRule) Description() string {
	return "Detects tool execution timeouts from status, timeout error messages, or latency exceeding the configured threshold."
}

func (r *TimeoutRule) Classify(run model.Run, ctx classifier.RuleContext) []classifier.Failure {
	var failures []classifier.Failure
	for _, step := range run.Steps {
		if matched, reason := IsTimeoutStep(step, ctx.TimeoutThresholdMS); matched {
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

// IsTimeoutStep checks whether a single log step represents a tool timeout.
func IsTimeoutStep(step model.LogEntry, thresholdMS int64) (bool, string) {
	status := step.NormalizedStatus()
	if status == model.StatusTimeout {
		return true, fmt.Sprintf("tool %q timed out (status=%q, latency=%dms)", step.Tool, step.Status, step.LatencyMS)
	}

	errLower := strings.ToLower(step.Error)
	if errLower != "" {
		timeoutPatterns := []string{
			"timeout",
			"timed out",
			"deadline exceeded",
			"context deadline",
			"504 gateway",
		}
		for _, pat := range timeoutPatterns {
			if strings.Contains(errLower, pat) {
				return true, fmt.Sprintf("tool %q failed with timeout error: %s", step.Tool, step.Error)
			}
		}
	}

	if !step.IsFinalAnswer() && thresholdMS > 0 && step.LatencyMS > thresholdMS {
		return true, fmt.Sprintf("tool %q latency %dms exceeded timeout threshold %dms", step.Tool, step.LatencyMS, thresholdMS)
	}

	return false, ""
}
