package rules

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// UnitMismatchRule detects unit inconsistencies between a tool's input and its output.
// Supported units include meters, kilometers, seconds, minutes, hours, kilograms, grams,
// Celsius, Fahrenheit, Kelvin, miles, feet, and pounds.
type UnitMismatchRule struct{}

func (r *UnitMismatchRule) Name() string {
	return "unit_mismatch"
}

func (r *UnitMismatchRule) Type() classifier.FailureType {
	return classifier.FailureUnitMismatch
}

func (r *UnitMismatchRule) Description() string {
	return "Detects unit inconsistencies between tool input expectations and tool output units."
}

var unitAliases = map[string]string{
	"m":          "meters",
	"meter":      "meters",
	"meters":     "meters",
	"metre":      "meters",
	"metres":     "meters",
	"km":         "kilometers",
	"kilometer":  "kilometers",
	"kilometers": "kilometers",
	"kilometre":  "kilometers",
	"kilometres": "kilometers",
	"mi":         "miles",
	"mile":       "miles",
	"miles":      "miles",
	"ft":         "feet",
	"foot":       "feet",
	"feet":       "feet",
	"s":          "seconds",
	"sec":        "seconds",
	"secs":       "seconds",
	"second":     "seconds",
	"seconds":    "seconds",
	"min":        "minutes",
	"mins":       "minutes",
	"minute":     "minutes",
	"minutes":    "minutes",
	"h":          "hours",
	"hr":         "hours",
	"hrs":        "hours",
	"hour":       "hours",
	"hours":      "hours",
	"kg":         "kilograms",
	"kilogram":   "kilograms",
	"kilograms":  "kilograms",
	"g":          "grams",
	"gram":       "grams",
	"grams":      "grams",
	"lb":         "pounds",
	"lbs":        "pounds",
	"pound":      "pounds",
	"pounds":     "pounds",
	"c":          "celsius",
	"°c":         "celsius",
	"degc":       "celsius",
	"celsius":    "celsius",
	"f":          "fahrenheit",
	"°f":         "fahrenheit",
	"degf":       "fahrenheit",
	"fahrenheit": "fahrenheit",
	"k":          "kelvin",
	"kelvin":     "kelvin",
}

var (
	// Matches explicit numeric values paired with a unit (e.g., "100 meters", "72 °F", "-10°C", "5.5kg").
	numUnitPattern = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.])-?\d+(?:\.\d+)?\s*(°[cf]|kilometers?|kilometres?|meters?|metres?|seconds?|minutes?|hours?|kilograms?|grams?|celsius|fahrenheit|kelvin|miles?|feet|foot|pounds?|km|kg|mi|ft|lbs?|sec|secs|mins?|hrs?|degc|degf|m|g|s|h|c|f|k)\b`)
	// Matches natural-language target unit phrases (e.g., "in meters", "to celsius").
	phraseUnitPattern = regexp.MustCompile(`(?i)\b(?:in|to|as|unit[:=]?)\s+(kilometers?|kilometres?|meters?|metres?|seconds?|minutes?|hours?|kilograms?|grams?|celsius|fahrenheit|kelvin|miles?|feet|pounds?|km|kg|lbs?|degc|degf|°c|°f)\b`)
)

func (r *UnitMismatchRule) Classify(run model.Run, _ classifier.RuleContext) []classifier.Failure {
	var failures []classifier.Failure
	for _, step := range run.Steps {
		if step.IsFinalAnswer() {
			continue
		}
		if step.NormalizedStatus() == model.StatusError || step.NormalizedStatus() == model.StatusTimeout {
			continue
		}

		expected := detectExpectedInputUnit(step.Input)
		actual := detectOutputUnit(step.Output)
		if expected != "" && actual != "" && expected != actual {
			failures = append(failures, classifier.Failure{
				RunID:       run.RunID,
				Step:        step.Step,
				Tool:        step.Tool,
				Type:        r.Type(),
				Rule:        r.Name(),
				Severity:    "medium",
				Explanation: fmt.Sprintf("tool %q unit mismatch: input expected %q but output returned %q", step.Tool, expected, actual),
			})
		}
	}
	return failures
}

func normalizeUnit(raw string) string {
	key := strings.ToLower(strings.TrimSpace(raw))
	return unitAliases[key]
}

func findJSONUnit(v any, keys []string, depth int) string {
	if depth > 6 || v == nil {
		return ""
	}
	switch x := v.(type) {
	case map[string]any:
		for _, k := range keys {
			if val, ok := x[k].(string); ok {
				if u := normalizeUnit(val); u != "" {
					return u
				}
			}
		}
		for _, child := range x {
			if u := findJSONUnit(child, keys, depth+1); u != "" {
				return u
			}
		}
	case []any:
		for _, item := range x {
			if u := findJSONUnit(item, keys, depth+1); u != "" {
				return u
			}
		}
	}
	return ""
}

func detectExpectedInputUnit(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var val any
	if err := json.Unmarshal(raw, &val); err == nil {
		// Prioritize explicit target/output unit keys so unit conversion calls are not flagged.
		if u := findJSONUnit(val, []string{"to_unit", "target_unit", "output_unit", "desired_unit", "unit", "units"}, 0); u != "" {
			return u
		}
	}
	text := model.ExtractText(raw)
	if m := phraseUnitPattern.FindStringSubmatch(text); len(m) == 2 {
		if u := normalizeUnit(m[1]); u != "" {
			return u
		}
	}
	if m := numUnitPattern.FindStringSubmatch(text); len(m) == 2 {
		if u := normalizeUnit(m[1]); u != "" {
			return u
		}
	}
	return ""
}

func detectOutputUnit(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var val any
	if err := json.Unmarshal(raw, &val); err == nil {
		if u := findJSONUnit(val, []string{"unit", "units", "output_unit", "result_unit"}, 0); u != "" {
			return u
		}
	}
	text := model.ExtractText(raw)
	if m := numUnitPattern.FindStringSubmatch(text); len(m) == 2 {
		if u := normalizeUnit(m[1]); u != "" {
			return u
		}
	}
	if m := phraseUnitPattern.FindStringSubmatch(text); len(m) == 2 {
		if u := normalizeUnit(m[1]); u != "" {
			return u
		}
	}
	return ""
}
