package classifier_test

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

func TestEngineIntegratedBehavior(t *testing.T) {
	engine := classifier.NewEngine(
		classifier.RuleContext{TimeoutThresholdMS: 3000, RepeatThreshold: 3},
		rules.DefaultRules()...,
	)

	tests := []struct {
		name      string
		runs      []model.Run
		wantTypes []classifier.FailureType
	}{
		{
			name: "clean successful execution yields zero failures",
			runs: []model.Run{
				{
					RunID: "clean-1",
					Steps: []model.LogEntry{
						{RunID: "clean-1", Step: 1, Tool: "weather_lookup", Input: raw(`{"city":"Tokyo","unit":"celsius"}`), Output: raw(`{"temp":22,"unit":"celsius"}`), LatencyMS: 180, Status: "ok"},
						{RunID: "clean-1", Step: 2, Tool: "final_answer", Output: raw(`"The current temperature in Tokyo is 22 celsius."`), LatencyMS: 20, Status: "final"},
					},
				},
			},
			wantTypes: nil,
		},
		{
			name: "timeout error suppresses generic tool_error on same step",
			runs: []model.Run{
				{
					RunID: "overlap-timeout",
					Steps: []model.LogEntry{
						{RunID: "overlap-timeout", Step: 1, Tool: "web_search", Error: "request timed out after 5000ms", LatencyMS: 5050, Status: "error"},
						{RunID: "overlap-timeout", Step: 2, Tool: "final_answer", Output: raw(`"Search failed."`), LatencyMS: 10, Status: "final"},
					},
				},
			},
			wantTypes: []classifier.FailureType{classifier.FailureToolTimeout},
		},
		{
			name: "invalid arguments suppresses generic tool_error on same step",
			runs: []model.Run{
				{
					RunID: "overlap-args",
					Steps: []model.LogEntry{
						{RunID: "overlap-args", Step: 1, Tool: "db_query", Error: "missing required parameter: table", LatencyMS: 12, Status: "error"},
						{RunID: "overlap-args", Step: 2, Tool: "final_answer", Output: raw(`"Unable to query."`), LatencyMS: 10, Status: "final"},
					},
				},
			},
			wantTypes: []classifier.FailureType{classifier.FailureInvalidArguments},
		},
		{
			name: "multiple simultaneous failures across one run",
			runs: []model.Run{
				{
					RunID: "multi-fail",
					Steps: []model.LogEntry{
						{RunID: "multi-fail", Step: 1, Tool: "distance_calc", Input: raw(`{"unit":"meters","from":"A","to":"B"}`), Output: raw(`{"value":4.2,"unit":"kilometers"}`), LatencyMS: 45, Status: "ok"},
						{RunID: "multi-fail", Step: 2, Tool: "inventory_check", Input: raw(`{"sku":"X1"}`), Output: raw(`{"stock":10}`), LatencyMS: 30, Status: "ok"},
						{RunID: "multi-fail", Step: 3, Tool: "inventory_check", Input: raw(`{"sku":"X1"}`), Output: raw(`{"stock":10}`), LatencyMS: 31, Status: "ok"},
						{RunID: "multi-fail", Step: 4, Tool: "inventory_check", Input: raw(`{"sku":"X1"}`), Output: raw(`{"stock":10}`), LatencyMS: 29, Status: "ok"},
						{RunID: "multi-fail", Step: 5, Tool: "pricing_api", Error: "upstream 500 internal error", LatencyMS: 120, Status: "error"},
					},
				},
			},
			wantTypes: []classifier.FailureType{
				classifier.FailureUnitMismatch,
				classifier.FailureRepeatedCallLoop,
				classifier.FailurePrematureStop,
				classifier.FailureToolError,
			},
		},
		{
			name: "multiple runs analyzed independently",
			runs: []model.Run{
				{
					RunID: "run-a",
					Steps: []model.LogEntry{
						{RunID: "run-a", Step: 1, Tool: "calc", Output: raw(`{"val":5}`), LatencyMS: 10, Status: "ok"},
						{RunID: "run-a", Step: 2, Tool: "final_answer", Output: raw(`"Result is 99."`), LatencyMS: 5, Status: "final"},
					},
				},
				{
					RunID: "run-b",
					Steps: []model.LogEntry{
						{RunID: "run-b", Step: 1, Tool: "calc", Output: raw(`{"val":5}`), LatencyMS: 10, Status: "ok"},
						{RunID: "run-b", Step: 2, Tool: "final_answer", Output: raw(`"Result is 5."`), LatencyMS: 5, Status: "final"},
					},
				},
			},
			wantTypes: []classifier.FailureType{classifier.FailureUngroundedNumber},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := engine.ClassifyRuns(tc.runs)
			if len(got) != len(tc.wantTypes) {
				t.Fatalf("got %d failures %+v, want %d types %v", len(got), got, len(tc.wantTypes), tc.wantTypes)
			}
			for i, want := range tc.wantTypes {
				if got[i].Type != want {
					t.Errorf("failure[%d].Type = %q, want %q", i, got[i].Type, want)
				}
			}
		})
	}
}

func TestPricingAPIHTTP503Classification(t *testing.T) {
	engine := classifier.NewEngine(classifier.DefaultRuleContext(), rules.DefaultRules()...)
	run := model.Run{
		RunID: "synth-run-0002",
		Steps: []model.LogEntry{
			{
				RunID:     "synth-run-0002",
				Step:      1,
				Tool:      "pricing_api",
				Input:     raw(`{"currency":"USD","sku":"SKU-209"}`),
				Error:     "upstream HTTP 503 service unavailable",
				LatencyMS: 230,
				Status:    "error",
			},
			{
				RunID:     "synth-run-0002",
				Step:      2,
				Tool:      "final_answer",
				Output:    raw(`"[SYNTHETIC] Pricing service returned an upstream error; please retry shortly."`),
				LatencyMS: 12,
				Status:    "final",
			},
		},
	}

	got := engine.ClassifyRun(run)
	if len(got) != 1 {
		t.Fatalf("got %d failures, want 1 (%+v)", len(got), got)
	}
	f := got[0]
	if f.Type != classifier.FailureToolError {
		t.Errorf("Type = %q, want %q", f.Type, classifier.FailureToolError)
	}
	if f.RunID != "synth-run-0002" || f.Step != 1 || f.Tool != "pricing_api" {
		t.Errorf("unexpected metadata: run_id=%q step=%d tool=%q", f.RunID, f.Step, f.Tool)
	}
}
