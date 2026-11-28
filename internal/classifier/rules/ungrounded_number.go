package rules

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

var (
	isoDatePattern   = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?Z?)?\b`)
	clockTimePattern = regexp.MustCompile(`\b\d{1,2}:\d{2}(?::\d{2})?\b`)
	listItemPattern  = regexp.MustCompile(`(?m)^\s*\d+[.)]\s+`)
	// Matches standalone numeric literals with optional sign, currency prefix, thousand separators, decimal, and % suffix.
	// Must not be adjacent to letters/underscores so identifiers like "v2" or "run_12" are ignored.
	numberTokenPattern = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])([$€£¥]?-?(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?%?)`)
)

// UngroundedNumberRule detects numeric claims in a final answer that do not appear
// in any tool output from the same run.
type UngroundedNumberRule struct{}

func (r *UngroundedNumberRule) Name() string {
	return "ungrounded_number"
}

func (r *UngroundedNumberRule) Type() classifier.FailureType {
	return classifier.FailureUngroundedNumber
}

func (r *UngroundedNumberRule) Description() string {
	return "Detects numeric claims in a final answer that cannot be traced to any tool output in the run."
}

type parsedNumber struct {
	raw       string
	value     float64
	isPercent bool
}

func (r *UngroundedNumberRule) Classify(run model.Run, _ classifier.RuleContext) []classifier.Failure {
	var grounded []parsedNumber
	var finalSteps []model.LogEntry

	for _, step := range run.Steps {
		if step.IsFinalAnswer() {
			finalSteps = append(finalSteps, step)
			continue
		}
		outText := step.OutputText()
		if outText != "" {
			grounded = append(grounded, extractNumbers(outText)...)
		}
	}

	if len(finalSteps) == 0 {
		return nil
	}

	var failures []classifier.Failure
	for _, finalStep := range finalSteps {
		status := finalStep.NormalizedStatus()
		if status == model.StatusError || status == model.StatusTimeout {
			continue
		}
		ansText := finalStep.OutputText()
		if strings.TrimSpace(ansText) == "" {
			continue
		}

		claims := extractNumbers(ansText)
		if len(claims) == 0 {
			continue
		}

		var ungrounded []string
		seen := make(map[string]bool)
		for _, claim := range claims {
			if !isGroundedNumber(claim, grounded) {
				if !seen[claim.raw] {
					seen[claim.raw] = true
					ungrounded = append(ungrounded, claim.raw)
				}
			}
		}

		if len(ungrounded) > 0 {
			failures = append(failures, classifier.Failure{
				RunID:       run.RunID,
				Step:        finalStep.Step,
				Tool:        finalStep.Tool,
				Type:        r.Type(),
				Rule:        r.Name(),
				Severity:    "medium",
				Explanation: fmt.Sprintf("final answer contains ungrounded numeric claim(s) not present in tool outputs: %s", strings.Join(ungrounded, ", ")),
			})
		}
	}

	return failures
}

func isGroundedNumber(claim parsedNumber, grounded []parsedNumber) bool {
	for _, g := range grounded {
		if approxEqual(claim.value, g.value) {
			return true
		}
		// Match percentage vs decimal ratio (e.g., tool output 0.25 and final answer 25%).
		if claim.isPercent && !g.isPercent && approxEqual(claim.value/100.0, g.value) {
			return true
		}
		if !claim.isPercent && g.isPercent && approxEqual(claim.value, g.value/100.0) {
			return true
		}
	}
	return false
}

func approxEqual(a, b float64) bool {
	diff := math.Abs(a - b)
	if diff <= 1e-6 {
		return true
	}
	scale := math.Max(math.Abs(a), math.Abs(b))
	return diff <= scale*1e-6
}

func extractNumbers(text string) []parsedNumber {
	cleaned := isoDatePattern.ReplaceAllString(text, " ")
	cleaned = clockTimePattern.ReplaceAllString(cleaned, " ")
	cleaned = listItemPattern.ReplaceAllString(cleaned, " ")

	matches := numberTokenPattern.FindAllStringSubmatchIndex(cleaned, -1)
	if len(matches) == 0 {
		return nil
	}

	var nums []parsedNumber
	for _, idx := range matches {
		start, end := idx[2], idx[3]
		// Skip numbers attached to alphanumeric identifiers via '-' (e.g., "SKU-104", "run-0001").
		if start > 0 && cleaned[start-1] == '-' && start >= 2 && isIdentChar(cleaned[start-2]) {
			continue
		}
		if cleaned[start] == '-' && start > 0 && isIdentChar(cleaned[start-1]) {
			continue
		}
		// Ensure trailing character is not an identifier char like letters/underscore (e.g. "2abc").
		if end < len(cleaned) {
			next := cleaned[end]
			if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '_' {
				// Allow unit suffixes directly attached like "25km" or "100ms" or "20C" or "72F"
				// by checking if the rest is a known short unit, otherwise skip identifier-attached digits.
				rest := cleaned[end:]
				if !startsWithUnitSuffix(rest) {
					continue
				}
			}
		}

		raw := cleaned[start:end]
		norm := strings.TrimSpace(raw)
		norm = strings.TrimLeft(norm, "$€£¥")
		isPct := strings.HasSuffix(norm, "%")
		norm = strings.TrimSuffix(norm, "%")
		norm = strings.ReplaceAll(norm, ",", "")
		if norm == "" || norm == "-" {
			continue
		}
		val, err := strconv.ParseFloat(norm, 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
			continue
		}
		nums = append(nums, parsedNumber{
			raw:       raw,
			value:     val,
			isPercent: isPct,
		})
	}
	return nums
}

func startsWithUnitSuffix(rest string) bool {
	lower := strings.ToLower(rest)
	for _, u := range []string{"ms", "km", "kg", "mg", "ml", "cm", "mm", "min", "sec", "hr", "hrs", "c", "f", "k", "m", "g", "s", "h"} {
		if strings.HasPrefix(lower, u) {
			after := len(u)
			if after == len(lower) || !isIdentChar(lower[after]) {
				return true
			}
		}
	}
	return false
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}
