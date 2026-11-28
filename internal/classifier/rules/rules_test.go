package rules_test

import (
	"encoding/json"
	"testing"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/classifier/rules"
	"agent-log-analyzer/internal/model"
)

func raw(s string) json.RawMessage {
	return json.RawMessage(s)
}

func TestTimeoutRule(t *testing.T) {
	rule := &rules.TimeoutRule{}
	ctx := classifier.RuleContext{TimeoutThresholdMS: 3000}

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
		wantStep  int
	}{
		{
			name: "normal fast tool call",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "search", LatencyMS: 120, Status: "ok"},
				},
			},
			wantCount: 0,
		},
		{
			name: "explicit timeout status",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 2, Tool: "db_query", LatencyMS: 1500, Status: "timeout", Error: "gateway timeout"},
				},
			},
			wantCount: 1,
			wantStep:  2,
		},
		{
			name: "latency exceeds threshold",
			run: model.Run{
				RunID: "r3",
				Steps: []model.LogEntry{
					{RunID: "r3", Step: 1, Tool: "web_fetch", LatencyMS: 4500, Status: "ok"},
				},
			},
			wantCount: 1,
			wantStep:  1,
		},
		{
			name: "error message indicates deadline exceeded",
			run: model.Run{
				RunID: "r4",
				Steps: []model.LogEntry{
					{RunID: "r4", Step: 3, Tool: "api_call", LatencyMS: 2900, Status: "error", Error: "context deadline exceeded"},
				},
			},
			wantCount: 1,
			wantStep:  3,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d (%+v)", len(got), tc.wantCount, got)
			}
			if tc.wantCount > 0 && got[0].Step != tc.wantStep {
				t.Errorf("got step %d, want %d", got[0].Step, tc.wantStep)
			}
		})
	}
}

func TestInvalidArgumentsRule(t *testing.T) {
	rule := &rules.InvalidArgumentsRule{}
	ctx := classifier.DefaultRuleContext()

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
	}{
		{
			name: "valid arguments",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "calc", Input: raw(`{"a":1,"b":2}`), Output: raw(`{"sum":3}`), Status: "ok"},
				},
			},
			wantCount: 0,
		},
		{
			name: "structured validation payload",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 1, Tool: "booking", Output: raw(`{"code":"INVALID_ARGUMENT","invalid_fields":["date"]}`), Status: "error"},
				},
			},
			wantCount: 1,
		},
		{
			name: "missing required parameter error message",
			run: model.Run{
				RunID: "r3",
				Steps: []model.LogEntry{
					{RunID: "r3", Step: 2, Tool: "weather", Error: "missing required parameter: city", Status: "error"},
				},
			},
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d (%+v)", len(got), tc.wantCount, got)
			}
		})
	}
}

func TestToolErrorRule(t *testing.T) {
	rule := &rules.ToolErrorRule{}
	ctx := classifier.DefaultRuleContext()

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
	}{
		{
			name: "clean execution",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "db", Status: "ok"},
				},
			},
			wantCount: 0,
		},
		{
			name: "status error with error message",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 1, Tool: "db", Status: "error", Error: "connection refused"},
				},
			},
			wantCount: 1,
		},
		{
			name: "pricing_api HTTP 503 ignores final_answer step",
			run: model.Run{
				RunID: "synth-run-0002",
				Steps: []model.LogEntry{
					{RunID: "synth-run-0002", Step: 1, Tool: "pricing_api", Input: raw(`{"currency":"USD","sku":"SKU-209"}`), Error: "upstream HTTP 503 service unavailable", LatencyMS: 230, Status: "error"},
					{RunID: "synth-run-0002", Step: 2, Tool: "final_answer", Output: raw(`"[SYNTHETIC] Pricing service returned an upstream error; please retry shortly."`), LatencyMS: 12, Status: "final"},
				},
			},
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d", len(got), tc.wantCount)
			}
			if tc.name == "pricing_api HTTP 503 ignores final_answer step" {
				if got[0].RunID != "synth-run-0002" || got[0].Step != 1 || got[0].Tool != "pricing_api" || got[0].Type != classifier.FailureToolError {
					t.Fatalf("unexpected failure metadata: %+v", got[0])
				}
			}
		})
	}
}

func TestRepeatedCallRule(t *testing.T) {
	rule := &rules.RepeatedCallRule{}
	ctx := classifier.DefaultRuleContext()

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
		wantStep  int
	}{
		{
			name: "two identical calls below threshold",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "search", Input: raw(`{"q":"alpha","limit":5}`), Status: "ok"},
					{RunID: "r1", Step: 2, Tool: "search", Input: raw(`{"limit":5,"q":"alpha"}`), Status: "ok"},
				},
			},
			wantCount: 0,
		},
		{
			name: "three identical calls with reordered JSON keys",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 1, Tool: "search", Input: raw(`{"q":"alpha","limit":5}`), Status: "ok"},
					{RunID: "r2", Step: 2, Tool: "search", Input: raw(`{"limit":5,"q":"alpha"}`), Status: "ok"},
					{RunID: "r2", Step: 3, Tool: "search", Input: raw(`{"q": "alpha", "limit": 5}`), Status: "ok"},
					{RunID: "r2", Step: 4, Tool: "search", Input: raw(`{"q": "alpha", "limit": 5}`), Status: "ok"},
				},
			},
			wantCount: 1,
			wantStep:  3,
		},
		{
			name: "three calls with different inputs",
			run: model.Run{
				RunID: "r3",
				Steps: []model.LogEntry{
					{RunID: "r3", Step: 1, Tool: "search", Input: raw(`{"q":"a"}`), Status: "ok"},
					{RunID: "r3", Step: 2, Tool: "search", Input: raw(`{"q":"b"}`), Status: "ok"},
					{RunID: "r3", Step: 3, Tool: "search", Input: raw(`{"q":"c"}`), Status: "ok"},
				},
			},
			wantCount: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d", len(got), tc.wantCount)
			}
			if tc.wantCount > 0 && got[0].Step != tc.wantStep {
				t.Errorf("got step %d, want %d", got[0].Step, tc.wantStep)
			}
		})
	}
}

func TestPrematureStopRule(t *testing.T) {
	rule := &rules.PrematureStopRule{}
	ctx := classifier.DefaultRuleContext()

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
	}{
		{
			name: "ends with valid final answer",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "search", Output: raw(`"ok"`), Status: "ok"},
					{RunID: "r1", Step: 2, Tool: "final_answer", Output: raw(`"Done."`), Status: "final"},
				},
			},
			wantCount: 0,
		},
		{
			name: "ends without final answer",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 1, Tool: "search", Output: raw(`"partial"`), Status: "ok"},
					{RunID: "r2", Step: 2, Tool: "db_query", Error: "failed", Status: "error"},
				},
			},
			wantCount: 1,
		},
		{
			name: "empty final answer counts as premature stop",
			run: model.Run{
				RunID: "r3",
				Steps: []model.LogEntry{
					{RunID: "r3", Step: 1, Tool: "final_answer", Output: raw(`""`), Status: "final"},
				},
			},
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d", len(got), tc.wantCount)
			}
		})
	}
}

func TestUngroundedNumberRule(t *testing.T) {
	rule := &rules.UngroundedNumberRule{}
	ctx := classifier.DefaultRuleContext()

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
	}{
		{
			name: "normalized comma currency percentage and trailing zeros match",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "pricing", Output: raw(`{"total":1250.5,"discount_ratio":0.15,"tax":42.00}`), Status: "ok"},
					{RunID: "r1", Step: 2, Tool: "final_answer", Output: raw(`"Total is $1,250.50 with a 15% discount and $42 tax on 2026-11-28 (v2)."`), Status: "final"},
				},
			},
			wantCount: 0,
		},
		{
			name: "markdown numbered list bullets do not false positive",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 1, Tool: "inventory", Output: raw(`{"stock":18}`), Status: "ok"},
					{RunID: "r2", Step: 2, Tool: "final_answer", Output: raw("\"Summary:\\n1. Stock count is 18 units.\\n2. Status nominal.\""), Status: "final"},
				},
			},
			wantCount: 0,
		},
		{
			name: "hyphenated identifiers like SKU-104 and run-0001 do not false positive",
			run: model.Run{
				RunID: "r2b",
				Steps: []model.LogEntry{
					{RunID: "r2b", Step: 1, Tool: "inventory", Output: raw(`{"stock":18,"delta":-3}`), Status: "ok"},
					{RunID: "r2b", Step: 2, Tool: "final_answer", Output: raw(`"Order SKU-104 (run-0001) has 18 items with delta -3."`), Status: "final"},
				},
			},
			wantCount: 0,
		},
		{
			name: "fabricated numeric claim detected",
			run: model.Run{
				RunID: "r3",
				Steps: []model.LogEntry{
					{RunID: "r3", Step: 1, Tool: "weather", Output: raw(`{"temp":21.5,"unit":"celsius"}`), Status: "ok"},
					{RunID: "r3", Step: 2, Tool: "final_answer", Output: raw(`"The temperature is 21.5 C with 84% humidity."`), Status: "final"},
				},
			},
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d (%+v)", len(got), tc.wantCount, got)
			}
		})
	}
}

func TestUnitMismatchRule(t *testing.T) {
	rule := &rules.UnitMismatchRule{}
	ctx := classifier.DefaultRuleContext()

	tests := []struct {
		name      string
		run       model.Run
		wantCount int
	}{
		{
			name: "matching units meters",
			run: model.Run{
				RunID: "r1",
				Steps: []model.LogEntry{
					{RunID: "r1", Step: 1, Tool: "distance", Input: raw(`{"unit":"meters","a":"A","b":"B"}`), Output: raw(`{"distance":450,"unit":"m"}`), Status: "ok"},
				},
			},
			wantCount: 0,
		},
		{
			name: "valid unit conversion from celsius to fahrenheit",
			run: model.Run{
				RunID: "r2",
				Steps: []model.LogEntry{
					{RunID: "r2", Step: 1, Tool: "convert", Input: raw(`{"value":20,"from_unit":"celsius","to_unit":"fahrenheit"}`), Output: raw(`{"value":68,"unit":"fahrenheit"}`), Status: "ok"},
				},
			},
			wantCount: 0,
		},
		{
			name: "meters vs kilometers mismatch",
			run: model.Run{
				RunID: "r3",
				Steps: []model.LogEntry{
					{RunID: "r3", Step: 1, Tool: "distance", Input: raw(`{"target_unit":"meters"}`), Output: raw(`{"value":12.4,"unit":"kilometers"}`), Status: "ok"},
				},
			},
			wantCount: 1,
		},
		{
			name: "nested JSON unit mismatch",
			run: model.Run{
				RunID: "r3b",
				Steps: []model.LogEntry{
					{RunID: "r3b", Step: 1, Tool: "distance", Input: raw(`{"params":{"unit":"meters"}}`), Output: raw(`{"result":{"unit":"km","val":4.2}}`), Status: "ok"},
				},
			},
			wantCount: 1,
		},
		{
			name: "celsius vs fahrenheit mismatch",
			run: model.Run{
				RunID: "r4",
				Steps: []model.LogEntry{
					{RunID: "r4", Step: 1, Tool: "weather", Input: raw(`{"city":"Paris","unit":"celsius"}`), Output: raw(`"72 °F"`), Status: "ok"},
				},
			},
			wantCount: 1,
		},
		{
			name: "seconds vs minutes mismatch",
			run: model.Run{
				RunID: "r5",
				Steps: []model.LogEntry{
					{RunID: "r5", Step: 1, Tool: "timer", Input: raw(`"duration in seconds"`), Output: raw(`"5 minutes"`), Status: "ok"},
				},
			},
			wantCount: 1,
		},
		{
			name: "kilograms vs grams mismatch",
			run: model.Run{
				RunID: "r6",
				Steps: []model.LogEntry{
					{RunID: "r6", Step: 1, Tool: "weight", Input: raw(`{"unit":"kilograms"}`), Output: raw(`{"weight":2500,"unit":"g"}`), Status: "ok"},
				},
			},
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rule.Classify(tc.run, ctx)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d failures, want %d (%+v)", len(got), tc.wantCount, got)
			}
		})
	}
}
