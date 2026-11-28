package rules

import "agent-log-analyzer/internal/classifier"

// DefaultRules returns instances of all seven built-in failure detection rules.
func DefaultRules() []classifier.Rule {
	return []classifier.Rule{
		&TimeoutRule{},
		&InvalidArgumentsRule{},
		&ToolErrorRule{},
		&RepeatedCallRule{},
		&PrematureStopRule{},
		&UngroundedNumberRule{},
		&UnitMismatchRule{},
	}
}
