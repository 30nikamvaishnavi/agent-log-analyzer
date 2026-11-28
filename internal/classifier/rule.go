package classifier

import "agent-log-analyzer/internal/model"

// FailureType identifies a canonical agent execution failure mode.
type FailureType string

const (
	FailureToolTimeout      FailureType = "tool_timeout"
	FailureToolError        FailureType = "tool_error"
	FailureInvalidArguments FailureType = "invalid_arguments"
	FailureRepeatedCallLoop FailureType = "repeated_call_loop"
	FailurePrematureStop    FailureType = "premature_stop"
	FailureUngroundedNumber FailureType = "ungrounded_number"
	FailureUnitMismatch     FailureType = "unit_mismatch"
)

// AllFailureTypes returns all supported failure modes in canonical display order.
func AllFailureTypes() []FailureType {
	return []FailureType{
		FailureToolTimeout,
		FailureToolError,
		FailureInvalidArguments,
		FailureRepeatedCallLoop,
		FailurePrematureStop,
		FailureUngroundedNumber,
		FailureUnitMismatch,
	}
}

// RuleContext provides configurable thresholds and runtime options to rules.
type RuleContext struct {
	TimeoutThresholdMS int64
	RepeatThreshold    int
}

// DefaultRuleContext returns default thresholds for classification.
func DefaultRuleContext() RuleContext {
	return RuleContext{
		TimeoutThresholdMS: 5000,
		RepeatThreshold:    3,
	}
}

// Failure describes a single detected agent failure mode.
type Failure struct {
	RunID       string      `json:"run_id"`
	Step        int         `json:"step"`
	Tool        string      `json:"tool"`
	Type        FailureType `json:"type"`
	Rule        string      `json:"rule"`
	Severity    string      `json:"severity"`
	Explanation string      `json:"explanation"`
}

// Rule defines the pluggable interface implemented by all failure detectors.
type Rule interface {
	Name() string
	Type() FailureType
	Description() string
	Classify(run model.Run, ctx RuleContext) []Failure
}
