package rules

import (
	"fmt"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// RepeatedCallRule detects loops where the same tool is invoked with identical input
// three or more times (configurable via RuleContext.RepeatThreshold) within the same run.
type RepeatedCallRule struct{}

func (r *RepeatedCallRule) Name() string {
	return "repeated_call_loop"
}

func (r *RepeatedCallRule) Type() classifier.FailureType {
	return classifier.FailureRepeatedCallLoop
}

func (r *RepeatedCallRule) Description() string {
	return "Detects repeated identical tool calls (same tool and canonical input) occurring 3 or more times in one run."
}

type callSignature struct {
	tool  string
	input string
}

func (r *RepeatedCallRule) Classify(run model.Run, ctx classifier.RuleContext) []classifier.Failure {
	threshold := ctx.RepeatThreshold
	if threshold <= 0 {
		threshold = 3
	}

	var order []callSignature
	stepsBySig := make(map[callSignature][]model.LogEntry)

	for _, step := range run.Steps {
		if step.IsFinalAnswer() {
			continue
		}
		tool := step.NormalizedTool()
		if tool == "" {
			continue
		}
		sig := callSignature{
			tool:  tool,
			input: step.CanonicalInput(),
		}
		if _, seen := stepsBySig[sig]; !seen {
			order = append(order, sig)
		}
		stepsBySig[sig] = append(stepsBySig[sig], step)
	}

	var failures []classifier.Failure
	for _, sig := range order {
		calls := stepsBySig[sig]
		if len(calls) >= threshold {
			triggerStep := calls[threshold-1]
			stepNums := make([]int, len(calls))
			for i, c := range calls {
				stepNums[i] = c.Step
			}
			failures = append(failures, classifier.Failure{
				RunID:       run.RunID,
				Step:        triggerStep.Step,
				Tool:        triggerStep.Tool,
				Type:        r.Type(),
				Rule:        r.Name(),
				Severity:    "high",
				Explanation: fmt.Sprintf("tool %q called %d times with identical input (steps %v)", triggerStep.Tool, len(calls), stepNums),
			})
		}
	}
	return failures
}
