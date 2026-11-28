package classifier

import (
	"sort"

	"agent-log-analyzer/internal/model"
)

// Engine executes registered classification rules against agent runs and
// applies documented precedence deduplication for overlapping step-level root causes.
type Engine struct {
	rules []Rule
	ctx   RuleContext
}

// NewEngine constructs a classification engine with the supplied context and rules.
func NewEngine(ctx RuleContext, rules ...Rule) *Engine {
	if ctx.TimeoutThresholdMS <= 0 {
		ctx.TimeoutThresholdMS = DefaultRuleContext().TimeoutThresholdMS
	}
	if ctx.RepeatThreshold <= 0 {
		ctx.RepeatThreshold = DefaultRuleContext().RepeatThreshold
	}
	copied := make([]Rule, len(rules))
	copy(copied, rules)
	return &Engine{
		rules: copied,
		ctx:   ctx,
	}
}

// Register appends a custom rule to the engine, preserving pluggable extensibility.
func (e *Engine) Register(rule Rule) {
	if rule != nil {
		e.rules = append(e.rules, rule)
	}
}

// Rules returns a copy of registered rules.
func (e *Engine) Rules() []Rule {
	out := make([]Rule, len(e.rules))
	copy(out, e.rules)
	return out
}

// Context returns the engine's RuleContext.
func (e *Engine) Context() RuleContext {
	return e.ctx
}

// ClassifyRun runs every registered rule on a single run and deduplicates overlapping
// step-level error root causes.
//
// Overlapping-Rule Behavior:
//   - Step-level execution failures share a root-cause hierarchy:
//     tool_timeout > invalid_arguments > tool_error.
//     If a step triggers tool_timeout or invalid_arguments, a generic tool_error on that
//     same (run_id, step) is suppressed so the failure is not double-counted.
//   - Orthogonal failures (e.g., repeated_call_loop, unit_mismatch, ungrounded_number,
//     premature_stop) are preserved alongside any step-level failures because they represent
//     distinct failure modes.
//   - Identical (run_id, step, type) duplicates are collapsed to a single failure entry.
func (e *Engine) ClassifyRun(run model.Run) []Failure {
	var raw []Failure
	for _, r := range e.rules {
		raw = append(raw, r.Classify(run, e.ctx)...)
	}
	return deduplicateFailures(raw)
}

// ClassifyRuns classifies all runs in order and returns a flat slice of failures
// as well as a map keyed by RunID.
func (e *Engine) ClassifyRuns(runs []model.Run) ([]Failure, map[string][]Failure) {
	byRun := make(map[string][]Failure, len(runs))
	var all []Failure
	for _, run := range runs {
		fs := e.ClassifyRun(run)
		if len(fs) > 0 {
			byRun[run.RunID] = fs
			all = append(all, fs...)
		}
	}
	return all, byRun
}

type stepKey struct {
	runID string
	step  int
}

type exactKey struct {
	runID string
	step  int
	ftype FailureType
}

func deduplicateFailures(failures []Failure) []Failure {
	if len(failures) == 0 {
		return nil
	}

	hasSpecificStepError := make(map[stepKey]bool)
	for _, f := range failures {
		if f.Type == FailureToolTimeout || f.Type == FailureInvalidArguments {
			hasSpecificStepError[stepKey{runID: f.RunID, step: f.Step}] = true
		}
	}

	seen := make(map[exactKey]bool, len(failures))
	result := make([]Failure, 0, len(failures))

	for _, f := range failures {
		if f.Type == FailureToolError && hasSpecificStepError[stepKey{runID: f.RunID, step: f.Step}] {
			continue
		}
		ek := exactKey{runID: f.RunID, step: f.Step, ftype: f.Type}
		if seen[ek] {
			continue
		}
		seen[ek] = true
		result = append(result, f)
	}

	sort.SliceStable(result, func(i, j int) bool {
		if result[i].RunID != result[j].RunID {
			return result[i].RunID < result[j].RunID
		}
		if result[i].Step != result[j].Step {
			return result[i].Step < result[j].Step
		}
		return result[i].Type < result[j].Type
	})

	return result
}
