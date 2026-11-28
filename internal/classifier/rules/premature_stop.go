package rules

import (
	"fmt"
	"strings"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// PrematureStopRule detects runs that terminate without producing a valid final answer step.
type PrematureStopRule struct{}

func (r *PrematureStopRule) Name() string {
	return "premature_stop"
}

func (r *PrematureStopRule) Type() classifier.FailureType {
	return classifier.FailurePrematureStop
}

func (r *PrematureStopRule) Description() string {
	return "Detects runs that terminate without a valid non-empty final answer."
}

func (r *PrematureStopRule) Classify(run model.Run, _ classifier.RuleContext) []classifier.Failure {
	if len(run.Steps) == 0 {
		return nil
	}

	for _, step := range run.Steps {
		if step.IsFinalAnswer() {
			status := step.NormalizedStatus()
			if status != model.StatusError && status != model.StatusTimeout && strings.TrimSpace(step.OutputText()) != "" {
				return nil
			}
		}
	}

	last := run.Steps[len(run.Steps)-1]
	return []classifier.Failure{
		{
			RunID:       run.RunID,
			Step:        last.Step,
			Tool:        last.Tool,
			Type:        r.Type(),
			Rule:        r.Name(),
			Severity:    "high",
			Explanation: fmt.Sprintf("run %q ended at step %d (%s) without a valid final answer", run.RunID, last.Step, last.Tool),
		},
	}
}
